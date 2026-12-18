package watcher

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

// FileTriggerFunc is invoked by WatchService whenever a settled file is ready to be matched against rules.
type FileTriggerFunc func(ctx context.Context, src domain.WatchSource, fileCtx domain.FileContext) (matchedRuleIDs []string, deliveriesCreated int, err error)

type pendingEntry struct {
	sourceID  string
	eventType string
	size      int64
	modTime   time.Time
	lastSeen  time.Time
}

const (
	hashWorkerCount   = 2
	dispatchQueueSize = 128
)

type dispatchJob struct {
	src       domain.WatchSource
	absPath   string
	eventType string
	info      os.FileInfo
}

// Service monitors configured WatchSources using fsnotify (with automatic polling/reconcile fallback),
// debounces rapid writes via settle windows, persists per-file watermarks in SQLite,
// and dispatches stable files into the rule planner via a bounded hashing worker pool.
type Service struct {
	store                *store.Store
	sandbox              *security.PathSandbox
	clock                domain.Clock
	logger               *slog.Logger
	onFile               FileTriggerFunc
	backend              string // auto | native | polling
	defaultTimezone      string
	defaultSettleSeconds int
	reconcileInterval    time.Duration
	reconcileLookback    time.Duration

	mu            sync.Mutex
	sources       map[string]domain.WatchSource
	pending       map[string]pendingEntry // key: sourceID + "\x00" + absPath
	warnedMissing map[string]bool
	fsw           *fsnotify.Watcher
	watchedDirs   map[string]string // dir -> sourceID
	reloadCh      chan struct{}
	dispatchCh    chan dispatchJob
}

type ServiceOptions struct {
	Store                *store.Store
	Sandbox              *security.PathSandbox
	Clock                domain.Clock
	Logger               *slog.Logger
	OnFile               FileTriggerFunc
	Backend              string
	DefaultTimezone      string
	DefaultSettleSeconds int
	ReconcileInterval    time.Duration
	ReconcileLookback    time.Duration
}

func NewService(opts ServiceOptions) *Service {
	if opts.Clock == nil {
		opts.Clock = domain.SystemClock{}
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.DefaultSettleSeconds <= 0 {
		opts.DefaultSettleSeconds = 5
	}
	if opts.ReconcileInterval <= 0 {
		opts.ReconcileInterval = 60 * time.Second
	}
	if opts.ReconcileLookback <= 0 {
		opts.ReconcileLookback = 5 * time.Minute
	}
	if opts.Backend == "" {
		opts.Backend = "auto"
	}
	defaultTZ := strings.TrimSpace(opts.DefaultTimezone)
	if defaultTZ == "" {
		defaultTZ = "UTC"
	}
	return &Service{
		store:                opts.Store,
		sandbox:              opts.Sandbox,
		clock:                opts.Clock,
		logger:               opts.Logger,
		onFile:               opts.OnFile,
		backend:              opts.Backend,
		defaultTimezone:      defaultTZ,
		defaultSettleSeconds: opts.DefaultSettleSeconds,
		reconcileInterval:    opts.ReconcileInterval,
		reconcileLookback:    opts.ReconcileLookback,
		sources:              make(map[string]domain.WatchSource),
		pending:              make(map[string]pendingEntry),
		warnedMissing:        make(map[string]bool),
		watchedDirs:          make(map[string]string),
		reloadCh:             make(chan struct{}, 1),
	}
}

// RequestReload signals the watch loop to re-read WatchSources from SQLite immediately.
func (s *Service) RequestReload() {
	select {
	case s.reloadCh <- struct{}{}:
	default:
	}
}

// Run starts watching until ctx is canceled.
func (s *Service) Run(ctx context.Context) error {
	dispatchCh := make(chan dispatchJob, dispatchQueueSize)
	s.mu.Lock()
	s.dispatchCh = dispatchCh
	s.mu.Unlock()

	var workersWG sync.WaitGroup
	for range hashWorkerCount {
		workersWG.Add(1)
		go func() {
			defer workersWG.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case job, ok := <-dispatchCh:
					if !ok {
						return
					}
					s.dispatchFile(ctx, job.src, job.absPath, job.eventType, job.info)
				}
			}
		}()
	}
	defer func() {
		s.mu.Lock()
		s.dispatchCh = nil
		s.mu.Unlock()
		close(dispatchCh)
		workersWG.Wait()
	}()

	if s.backend != "polling" {
		w, err := fsnotify.NewWatcher()
		if err != nil {
			s.logger.Warn("fsnotify unavailable, falling back to polling", "err", err)
		} else {
			s.fsw = w
			defer func() { _ = w.Close() }()
		}
	}

	if err := s.reloadSources(ctx); err != nil {
		s.logger.Warn("initial watch source reload failed", "err", err)
	}
	s.reconcileAll(ctx)

	settleTicker := time.NewTicker(1 * time.Second)
	defer settleTicker.Stop()
	reconcileTicker := time.NewTicker(s.reconcileInterval)
	defer reconcileTicker.Stop()

	var fswEvents <-chan fsnotify.Event
	var fswErrors <-chan error
	if s.fsw != nil {
		fswEvents = s.fsw.Events
		fswErrors = s.fsw.Errors
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.reloadCh:
			if err := s.reloadSources(ctx); err != nil {
				s.logger.Warn("watch source reload failed", "err", err)
			} else {
				s.reconcileAll(ctx)
			}
		case ev, ok := <-fswEvents:
			if !ok {
				fswEvents = nil
				continue
			}
			s.handleFSNotifyEvent(ev)
		case err, ok := <-fswErrors:
			if !ok {
				fswErrors = nil
				continue
			}
			s.logger.Warn("fsnotify error", "err", err)
		case <-settleTicker.C:
			s.flushSettled(ctx)
		case <-reconcileTicker.C:
			_ = s.reloadSources(ctx)
			s.reconcileAll(ctx)
		}
	}
}

// ReconcileSource performs an explicit on-demand reconcile scan for a single WatchSource.
func (s *Service) ReconcileSource(ctx context.Context, sourceID string, lookback time.Duration) (int, error) {
	src, err := s.store.GetWatchSource(ctx, sourceID)
	if err != nil {
		return 0, err
	}
	if lookback <= 0 {
		lookback = s.reconcileLookback
	}
	since := s.clock.Now().Add(-lookback)
	return s.scanSourceDir(ctx, src, since, true)
}

func (s *Service) reloadSources(ctx context.Context) error {
	list, err := s.store.ListWatchSources(ctx)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	active := make(map[string]domain.WatchSource, len(list))
	for _, src := range list {
		if !src.Enabled {
			continue
		}
		safePath, sbErr := s.sandbox.Resolve(src.Path)
		if sbErr != nil {
			if !s.warnedMissing[src.ID] {
				s.logger.Warn("watch source path rejected by sandbox", "source", src.Name, "path", src.Path, "err", sbErr)
				s.warnedMissing[src.ID] = true
			}
			continue
		}
		src.Path = safePath
		info, statErr := os.Stat(safePath)
		if statErr != nil || !info.IsDir() {
			if !s.warnedMissing[src.ID] {
				s.logger.Warn("watch source directory missing or unreadable", "source", src.Name, "path", safePath)
				s.warnedMissing[src.ID] = true
			}
			continue
		}
		s.warnedMissing[src.ID] = false
		active[src.ID] = src
	}
	s.sources = active

	if s.fsw == nil {
		return nil
	}

	desiredDirs := make(map[string]string)
	for _, src := range active {
		if src.Recursive {
			_ = filepath.WalkDir(src.Path, func(p string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return nil //nolint:nilerr // skip unreadable subdirectories without aborting walk
				}
				if d.IsDir() {
					desiredDirs[p] = src.ID
				}
				return nil
			})
		} else {
			desiredDirs[src.Path] = src.ID
		}
	}

	for dir := range s.watchedDirs {
		if _, keep := desiredDirs[dir]; !keep {
			_ = s.fsw.Remove(dir)
			delete(s.watchedDirs, dir)
		}
	}
	for dir, srcID := range desiredDirs {
		if _, exists := s.watchedDirs[dir]; !exists {
			if addErr := s.fsw.Add(dir); addErr != nil {
				s.logger.Warn("failed to attach fsnotify watcher", "dir", dir, "err", addErr)
				continue
			}
			s.watchedDirs[dir] = srcID
		}
	}
	return nil
}

func (s *Service) handleFSNotifyEvent(ev fsnotify.Event) {
	var eventType string
	switch {
	case ev.Has(fsnotify.Create):
		eventType = "created"
	case ev.Has(fsnotify.Write):
		eventType = "modified"
	case ev.Has(fsnotify.Rename):
		// Files moved/renamed into a watched directory exist on disk and are processed as created.
		eventType = "created"
	default:
		// fsnotify.Remove / Chmod are ignored; missing files are pruned during reconcile.
		return
	}

	absPath, err := filepath.Abs(ev.Name)
	if err != nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Find owning WatchSource
	var matchedSrc *domain.WatchSource
	for id := range s.sources {
		src := s.sources[id]
		if rel, relErr := filepath.Rel(src.Path, absPath); relErr == nil && !strings.HasPrefix(rel, "..") {
			if !src.Recursive && strings.Contains(filepath.ToSlash(rel), "/") {
				continue
			}
			cp := src
			matchedSrc = &cp
			break
		}
	}
	if matchedSrc == nil {
		return
	}

	// If a new subdirectory is created under a recursive source, watch it immediately.
	if eventType == "created" && matchedSrc.Recursive && s.fsw != nil {
		if info, statErr := os.Stat(absPath); statErr == nil && info.IsDir() {
			if _, exists := s.watchedDirs[absPath]; !exists {
				if err := s.fsw.Add(absPath); err == nil {
					s.watchedDirs[absPath] = matchedSrc.ID
				}
			}
			return
		}
	}

	if !containsString(matchedSrc.Events, eventType) {
		return
	}
	rel, err := filepath.Rel(matchedSrc.Path, absPath)
	if err != nil {
		return
	}
	now := s.clock.Now()
	if !MatchSourceFiltersAt(rel, matchedSrc.IncludeGlobs, matchedSrc.ExcludeGlobs, matchedSrc.IgnoreHidden, now, s.defaultTimezone) {
		return
	}

	info, statErr := os.Stat(absPath)
	if statErr != nil || info.IsDir() {
		return
	}

	key := matchedSrc.ID + "\x00" + absPath
	s.pending[key] = pendingEntry{
		sourceID:  matchedSrc.ID,
		eventType: eventType,
		size:      info.Size(),
		modTime:   info.ModTime().UTC(),
		lastSeen:  now,
	}
}

func (s *Service) flushSettled(ctx context.Context) {
	now := s.clock.Now()
	type readyItem struct {
		src       domain.WatchSource
		absPath   string
		eventType string
		info      os.FileInfo
	}
	var ready []readyItem

	s.mu.Lock()
	for key, entry := range s.pending {
		src, exists := s.sources[entry.sourceID]
		if !exists {
			delete(s.pending, key)
			continue
		}
		absPath := strings.SplitN(key, "\x00", 2)[1]
		info, statErr := os.Stat(absPath)
		if statErr != nil || info.IsDir() {
			delete(s.pending, key)
			continue
		}
		// If file size or mtime changed since last check, reset settle timer.
		if info.Size() != entry.size || !info.ModTime().UTC().Equal(entry.modTime) {
			entry.size = info.Size()
			entry.modTime = info.ModTime().UTC()
			entry.lastSeen = now
			s.pending[key] = entry
			continue
		}
		settle := s.effectiveSettle(src)
		if now.Sub(entry.lastSeen) >= settle {
			delete(s.pending, key)
			ready = append(ready, readyItem{
				src:       src,
				absPath:   absPath,
				eventType: entry.eventType,
				info:      info,
			})
		}
	}
	s.mu.Unlock()

	for _, item := range ready {
		s.enqueueDispatch(ctx, dispatchJob(item))
	}
}

func (s *Service) effectiveSettle(src domain.WatchSource) time.Duration {
	sec := src.SettleSeconds
	if sec <= 0 {
		sec = s.defaultSettleSeconds
	}
	if sec <= 0 {
		sec = 5
	}
	return time.Duration(sec) * time.Second
}

func (s *Service) enqueueDispatch(ctx context.Context, job dispatchJob) {
	s.mu.Lock()
	ch := s.dispatchCh
	s.mu.Unlock()
	if ch == nil {
		s.dispatchFile(ctx, job.src, job.absPath, job.eventType, job.info)
		return
	}
	select {
	case ch <- job:
	case <-ctx.Done():
	}
}

func (s *Service) reconcileAll(ctx context.Context) {
	s.mu.Lock()
	srcs := make([]domain.WatchSource, 0, len(s.sources))
	for _, src := range s.sources {
		srcs = append(srcs, src)
	}
	s.mu.Unlock()

	for _, src := range srcs {
		if _, err := s.reconcileSourcePersistent(ctx, src); err != nil {
			s.logger.Warn("watch source reconcile failed", "source", src.Name, "err", err)
		}
	}
}

// ReconcileSourcePersistent performs one persistent-watermark reconcile pass for a WatchSource.
// Exported for deterministic unit testing of downtime catch-up and restart deduplication.
func (s *Service) ReconcileSourcePersistent(ctx context.Context, sourceID string) (int, error) {
	src, err := s.store.GetWatchSource(ctx, sourceID)
	if err != nil {
		return 0, err
	}
	return s.reconcileSourcePersistent(ctx, src)
}

func (s *Service) reconcileSourcePersistent(ctx context.Context, src domain.WatchSource) (int, error) {
	safeRoot, err := s.sandbox.Resolve(src.Path)
	if err != nil {
		return 0, err
	}
	src.Path = safeRoot

	states, err := s.store.ListWatchFileStates(ctx, src.ID)
	if err != nil {
		return 0, err
	}

	now := s.clock.Now()
	settle := s.effectiveSettle(src)
	isFirstScan := src.LastReconciledAt == nil
	seenOnDisk := make(map[string]struct{})
	toUpsert := make([]domain.WatchFileState, 0)
	dispatched := 0

	walkErr := filepath.WalkDir(safeRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil //nolint:nilerr // skip unreadable entries during reconcile walk
		}
		if p == safeRoot {
			return nil
		}
		if d.IsDir() {
			if !src.Recursive {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(safeRoot, p)
		if relErr != nil {
			return nil //nolint:nilerr // skip entries outside root
		}
		if !MatchSourceFiltersAt(rel, src.IncludeGlobs, src.ExcludeGlobs, src.IgnoreHidden, now, s.defaultTimezone) {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return nil //nolint:nilerr // file may have vanished mid-scan
		}
		normRel := filepath.ToSlash(rel)
		seenOnDisk[normRel] = struct{}{}

		size := info.Size()
		mod := info.ModTime().UTC()
		mtimeNS := mod.UnixNano()

		prev, existed := states[normRel]
		if existed && prev.Size == size && prev.MtimeUnixNS == mtimeNS {
			return nil
		}

		// Brand-new WatchSource: record pre-existing historical files silently as baseline.
		if isFirstScan && !src.CreatedAt.IsZero() && mod.Before(src.CreatedAt) {
			toUpsert = append(toUpsert, domain.WatchFileState{
				WatchSourceID: src.ID,
				RelPath:       normRel,
				Size:          size,
				MtimeUnixNS:   mtimeNS,
				UpdatedAt:     now,
			})
			return nil
		}

		// Skip files that are still actively being written.
		if now.Sub(mod) < settle {
			return nil
		}

		eventType := "created"
		if existed {
			eventType = "modified"
		}
		if containsString(src.Events, eventType) {
			// Do NOT commit watch_file_states until dispatchFile's onFile succeeds.
			dispatched++
			s.enqueueDispatch(ctx, dispatchJob{
				src:       src,
				absPath:   p,
				eventType: eventType,
				info:      info,
			})
		} else {
			toUpsert = append(toUpsert, domain.WatchFileState{
				WatchSourceID: src.ID,
				RelPath:       normRel,
				Size:          size,
				MtimeUnixNS:   mtimeNS,
				UpdatedAt:     now,
			})
		}
		return nil
	})
	if walkErr != nil {
		return dispatched, walkErr
	}

	if len(toUpsert) > 0 {
		if err := s.store.UpsertWatchFileStatesBatch(ctx, toUpsert); err != nil {
			s.logger.Warn("failed to upsert watch_file_states", "source", src.ID, "err", err)
		}
	}

	missing := make([]string, 0)
	for rel := range states {
		if _, ok := seenOnDisk[rel]; !ok {
			missing = append(missing, rel)
		}
	}
	if len(missing) > 0 {
		if err := s.store.DeleteWatchFileStates(ctx, src.ID, missing); err != nil {
			s.logger.Warn("failed to prune missing watch_file_states", "source", src.ID, "err", err)
		}
	}

	if err := s.store.UpdateWatchSourceLastReconciled(ctx, src.ID, now); err != nil {
		s.logger.Warn("failed to update last_reconciled_at", "source", src.ID, "err", err)
	} else {
		t := now
		s.mu.Lock()
		if cached, ok := s.sources[src.ID]; ok {
			cached.LastReconciledAt = &t
			s.sources[src.ID] = cached
		}
		s.mu.Unlock()
	}

	return dispatched, nil
}

func (s *Service) scanSourceDir(ctx context.Context, src domain.WatchSource, since time.Time, immediate bool) (int, error) {
	safeRoot, err := s.sandbox.Resolve(src.Path)
	if err != nil {
		return 0, err
	}
	src.Path = safeRoot

	now := s.clock.Now()
	settle := s.effectiveSettle(src)
	isFirstScan := src.LastReconciledAt == nil
	baselineUpserts := make([]domain.WatchFileState, 0)
	found := 0

	walkErr := filepath.WalkDir(safeRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // skip unreadable entries during reconcile walk
		}
		if p == safeRoot {
			return nil
		}
		if d.IsDir() {
			if !src.Recursive {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(safeRoot, p)
		if relErr != nil {
			return nil //nolint:nilerr // skip entries outside root
		}
		if !MatchSourceFiltersAt(rel, src.IncludeGlobs, src.ExcludeGlobs, src.IgnoreHidden, now, s.defaultTimezone) {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return nil //nolint:nilerr // file may have vanished mid-scan
		}
		mod := info.ModTime().UTC()
		if mod.Before(since) {
			// When Scan Now runs before any prior reconcile, record older files as baseline
			// so subsequent automatic reconciles do not replay historical files.
			if isFirstScan {
				baselineUpserts = append(baselineUpserts, domain.WatchFileState{
					WatchSourceID: src.ID,
					RelPath:       filepath.ToSlash(rel),
					Size:          info.Size(),
					MtimeUnixNS:   mod.UnixNano(),
					UpdatedAt:     now,
				})
			}
			return nil
		}
		// Skip files that are still actively being written unless manual immediate scan requested.
		if !immediate && now.Sub(mod) < settle {
			return nil
		}
		if !containsString(src.Events, "created") {
			baselineUpserts = append(baselineUpserts, domain.WatchFileState{
				WatchSourceID: src.ID,
				RelPath:       filepath.ToSlash(rel),
				Size:          info.Size(),
				MtimeUnixNS:   mod.UnixNano(),
				UpdatedAt:     now,
			})
			return nil
		}
		found++
		s.dispatchFile(ctx, src, p, "created", info)
		return nil
	})
	if walkErr == nil {
		if len(baselineUpserts) > 0 {
			_ = s.store.UpsertWatchFileStatesBatch(ctx, baselineUpserts)
		}
		_ = s.store.UpdateWatchSourceLastReconciled(ctx, src.ID, now)
	}
	return found, walkErr
}

func (s *Service) dispatchFile(ctx context.Context, src domain.WatchSource, absPath, eventType string, info os.FileInfo) {
	safePath, err := s.sandbox.Resolve(absPath)
	if err != nil {
		s.logger.Warn("blocked file event outside sandbox", "path", absPath, "err", err)
		return
	}
	rel, err := filepath.Rel(src.Path, safePath)
	if err != nil {
		rel = info.Name()
	}
	hashHex, err := HashFileSHA256(safePath)
	if err != nil {
		s.logger.Warn("failed to hash file for event", "path", safePath, "err", err)
		return
	}
	ext := filepath.Ext(info.Name())
	stem := strings.TrimSuffix(info.Name(), ext)

	fileCtx := domain.FileContext{
		Path:         safePath,
		Root:         src.Path,
		RelativePath: filepath.ToSlash(rel),
		Name:         info.Name(),
		Stem:         stem,
		Ext:          ext,
		Size:         info.Size(),
		SizeHuman:    domain.FormatBytes(info.Size()),
		SHA256:       hashHex,
		ModTime:      info.ModTime().UTC(),
		Event:        eventType,
	}

	var matched []string
	var created int
	var onFileErr error
	if s.onFile != nil {
		matched, created, onFileErr = s.onFile(ctx, src, fileCtx)
		if onFileErr != nil {
			s.logger.Error("file trigger planning failed", "path", safePath, "err", onFileErr)
		}
	}

	_, _ = s.store.RecordFileEvent(ctx, domain.FileEvent{
		WatchSourceID:     src.ID,
		EventType:         eventType,
		Path:              safePath,
		RelativePath:      fileCtx.RelativePath,
		Size:              info.Size(),
		SHA256:            hashHex,
		MatchedRuleIDs:    matched,
		DeliveriesCreated: created,
	})
	// Commit watch_file_states ONLY when onFile succeeded so transient planning errors retry cleanly.
	if onFileErr == nil {
		_ = s.store.UpsertWatchFileState(ctx, domain.WatchFileState{
			WatchSourceID: src.ID,
			RelPath:       fileCtx.RelativePath,
			Size:          info.Size(),
			MtimeUnixNS:   info.ModTime().UTC().UnixNano(),
			SHA256:        hashHex,
			UpdatedAt:     s.clock.Now(),
		})
	}
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
