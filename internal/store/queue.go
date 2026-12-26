package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
)

// QueueStats summarizes live queue depth and backlog age.
type QueueStats struct {
	Staged        int        `json:"staged"`
	Pending       int        `json:"pending"`
	Retrying      int        `json:"retrying"`
	Running       int        `json:"running"`
	Succeeded     int        `json:"succeeded"`
	Failed        int        `json:"failed"`
	Canceled      int        `json:"canceled"`
	BacklogSec    float64    `json:"backlog_seconds"`
	NextAttemptAt *time.Time `json:"next_attempt_at,omitempty"`
}

// AutoPauseTransition reports when a terminal failure atomically tripped rule auto-pause.
type AutoPauseTransition struct {
	Triggered           bool
	RuleID              string
	RuleName            string
	ConsecutiveFailures int
	Threshold           int
	Reason              string
	CanceledDeliveries  int64
}

// CompletionPayload carries rendered output, external receipt, and optional Stage 1 artifact URLs recorded on success.
type CompletionPayload struct {
	RenderedSubject string
	RenderedBody    string
	Attachments     []domain.AttachmentRecord
	ArtifactURLs    map[string]string
	ExternalID      string
	DryRun          bool
	Attempt         domain.DeliveryAttempt
}

// EnqueueDelivery inserts a pending delivery guarded by idempotency_key.
// If an identical idempotency_key already exists, it returns (existing, false, nil).
func (s *Store) EnqueueDelivery(ctx context.Context, d domain.Delivery) (domain.Delivery, bool, error) {
	return s.EnqueueDeliveryWithBlobs(ctx, d, nil, nil)
}

// EnqueueDeliveryWithBlobs atomically inserts a delivery along with its delivery_blobs and signed_downloads
// in a single SQLite write transaction, eliminating any unpinned GC window between enqueue and blob linking.
func (s *Store) EnqueueDeliveryWithBlobs(
	ctx context.Context,
	d domain.Delivery,
	blobs []domain.DeliveryBlob,
	signedDownloads []domain.SignedDownload,
) (domain.Delivery, bool, error) {
	now := s.clock.Now()
	if d.ID == "" {
		d.ID = domain.NewID("dlv")
	}
	if d.Status == "" {
		d.Status = domain.DeliveryPending
	}
	if d.Stage <= 0 {
		d.Stage = 1
	}
	if d.MaxAttempts <= 0 {
		d.MaxAttempts = 5
	}
	if d.NextAttemptAt.IsZero() {
		d.NextAttemptAt = now
	}
	if d.Attachments == nil {
		d.Attachments = []domain.AttachmentRecord{}
	}
	d.CreatedAt = now
	d.UpdatedAt = now

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return d, false, fmt.Errorf("begin enqueue tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var completedAtVal any
	if d.CompletedAt != nil && !d.CompletedAt.IsZero() {
		completedAtVal = formatTime(*d.CompletedAt)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO deliveries (
			id, rule_id, action_id, channel_id, channel_category, channel_driver, channel_name,
			trigger_kind, idempotency_key, status, stage, pipeline_group_id, depends_on_id,
			priority, dry_run, plan_json,
			attempt_count, max_attempts, next_attempt_at, lease_owner,
			rendered_subject, rendered_body, attachments_json,
			last_error_code, last_error_msg, external_id, created_at, updated_at, completed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, '', '', '', ?, ?, ?, '', ?, ?, ?)
	`,
		d.ID, d.RuleID, d.ActionID, d.ChannelID, string(d.ChannelCategory), string(d.ChannelDriver), d.ChannelName,
		string(d.TriggerKind), d.IdempotencyKey, string(d.Status), d.Stage, d.PipelineGroupID, d.DependsOnID,
		d.Priority, boolToInt(d.DryRun), marshalJSON(d.Plan),
		d.MaxAttempts, formatTime(d.NextAttemptAt), marshalJSON(d.Attachments),
		d.LastErrorCode, d.LastErrorMsg,
		formatTime(d.CreatedAt), formatTime(d.UpdatedAt), completedAtVal,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			_ = tx.Rollback()
			existing, getErr := s.GetDeliveryByIdempotencyKey(ctx, d.IdempotencyKey)
			if getErr == nil {
				return existing, false, nil
			}
			return d, false, nil
		}
		return d, false, fmt.Errorf("enqueue delivery: %w", err)
	}

	for _, b := range blobs {
		ct := b.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO delivery_blobs (delivery_id, sha256, source_name, delivered_name, content_type, size)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(delivery_id, sha256) DO UPDATE SET
				source_name = excluded.source_name,
				delivered_name = excluded.delivered_name,
				content_type = excluded.content_type,
				size = excluded.size
		`, d.ID, b.SHA256, b.SourceName, b.DeliveredName, ct, b.Size); err != nil {
			return d, false, fmt.Errorf("enqueue delivery blob %s: %w", b.SHA256, err)
		}
	}

	for _, sd := range signedDownloads {
		if sd.ID == "" {
			sd.ID = domain.NewID("dln")
		}
		if sd.ContentType == "" {
			sd.ContentType = "application/octet-stream"
		}
		dlvID := sd.DeliveryID
		if dlvID == nil {
			idCopy := d.ID
			dlvID = &idCopy
		}
		createdAt := sd.CreatedAt
		if createdAt.IsZero() {
			createdAt = now
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO signed_downloads (
				id, token_hash, delivery_id, blob_sha256, filename, content_type,
				size, max_downloads, download_count, expires_at, created_at, last_download_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, NULL)
		`,
			sd.ID, sd.TokenHash, dlvID, sd.BlobSHA256, sd.Filename, sd.ContentType,
			sd.Size, sd.MaxDownloads, formatTime(sd.ExpiresAt), formatTime(createdAt),
		); err != nil {
			return d, false, fmt.Errorf("enqueue signed download %s: %w", sd.ID, err)
		}
	}

	if d.Status == domain.DeliveryFailed && d.RuleID != nil && *d.RuleID != "" && d.LastErrorCode != domain.ErrCodeStageDependencyFailed {
		recordRuleFailureTx(ctx, tx, *d.RuleID, d.ID, d.LastErrorMsg, formatTime(now))
	}

	if err := tx.Commit(); err != nil {
		return d, false, fmt.Errorf("commit enqueue tx: %w", err)
	}
	return d, true, nil
}

// ClaimNextBatch atomically selects and leases up to limit due pending deliveries.
func (s *Store) ClaimNextBatch(ctx context.Context, owner string, limit int, leaseDuration time.Duration) ([]domain.Delivery, error) {
	if limit <= 0 {
		limit = 1
	}
	now := s.clock.Now()
	nowStr := formatTime(now)
	leaseExp := formatTime(now.Add(leaseDuration))

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin claim tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `
		SELECT id FROM deliveries
		WHERE status = ? AND next_attempt_at <= ?
		ORDER BY priority DESC, created_at ASC
		LIMIT ?
	`, string(domain.DeliveryPending), nowStr, limit)
	if err != nil {
		return nil, fmt.Errorf("query pending deliveries: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			_ = rows.Close()
			return nil, scanErr
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	if len(ids) == 0 {
		return nil, nil
	}

	claimed := make([]domain.Delivery, 0, len(ids))
	for _, id := range ids {
		res, execErr := tx.ExecContext(ctx, `
			UPDATE deliveries
			SET status = ?, lease_owner = ?, lease_expires_at = ?, heartbeat_at = ?, updated_at = ?
			WHERE id = ? AND status = ?
		`, string(domain.DeliveryRunning), owner, leaseExp, nowStr, nowStr, id, string(domain.DeliveryPending))
		if execErr != nil {
			return nil, fmt.Errorf("claim delivery %s: %w", id, execErr)
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			continue
		}
		d, loadErr := scanDeliveryRow(tx.QueryRowContext(ctx, selectDeliverySQL+" WHERE id = ?", id))
		if loadErr != nil {
			return nil, loadErr
		}
		claimed = append(claimed, d)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit claim tx: %w", err)
	}
	return claimed, nil
}

// RenewLease extends the lease if and only if the caller still owns the running delivery.
func (s *Store) RenewLease(ctx context.Context, deliveryID, owner string, leaseDuration time.Duration) (bool, error) {
	now := s.clock.Now()
	res, err := s.writeDB.ExecContext(ctx, `
		UPDATE deliveries
		SET lease_expires_at = ?, heartbeat_at = ?, updated_at = ?
		WHERE id = ? AND status = ? AND lease_owner = ?
	`, formatTime(now.Add(leaseDuration)), formatTime(now), formatTime(now),
		deliveryID, string(domain.DeliveryRunning), owner)
	if err != nil {
		return false, fmt.Errorf("renew lease %s: %w", deliveryID, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ReleaseLease returns a running delivery immediately back to pending during graceful shutdown.
func (s *Store) ReleaseLease(ctx context.Context, deliveryID, owner string) error {
	now := formatTime(s.clock.Now())
	_, err := s.writeDB.ExecContext(ctx, `
		UPDATE deliveries
		SET status = ?, lease_owner = '', lease_expires_at = NULL, heartbeat_at = NULL, updated_at = ?
		WHERE id = ? AND status = ? AND lease_owner = ?
	`, string(domain.DeliveryPending), now, deliveryID, string(domain.DeliveryRunning), owner)
	return err
}

// ReapExpiredLeases reclaims running deliveries whose lease expired (crashed worker recovery).
func (s *Store) ReapExpiredLeases(ctx context.Context) (int64, error) {
	now := formatTime(s.clock.Now())
	res, err := s.writeDB.ExecContext(ctx, `
		UPDATE deliveries
		SET status = ?, lease_owner = '', lease_expires_at = NULL, heartbeat_at = NULL,
		    next_attempt_at = ?, updated_at = ?
		WHERE status = ? AND lease_expires_at IS NOT NULL AND lease_expires_at < ?
	`, string(domain.DeliveryPending), now, now, string(domain.DeliveryRunning), now)
	if err != nil {
		return 0, fmt.Errorf("reap expired leases: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// CompleteDelivery atomically marks a running delivery succeeded, records its attempt, and resets rule failure counters.
func (s *Store) CompleteDelivery(ctx context.Context, deliveryID, owner string, payload CompletionPayload) (bool, error) {
	now := s.clock.Now()
	nowStr := formatTime(now)

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE deliveries
		SET status = ?, dry_run = ?, attempt_count = attempt_count + 1,
		    lease_owner = '', lease_expires_at = NULL, heartbeat_at = NULL,
		    rendered_subject = ?, rendered_body = ?, attachments_json = ?,
		    external_id = ?, last_error_code = '', last_error_msg = '',
		    completed_at = ?, updated_at = ?
		WHERE id = ? AND status = ? AND lease_owner = ?
	`,
		string(domain.DeliverySucceeded), boolToInt(payload.DryRun),
		payload.RenderedSubject, payload.RenderedBody, marshalJSON(payload.Attachments),
		payload.ExternalID, nowStr, nowStr,
		deliveryID, string(domain.DeliveryRunning), owner,
	)
	if err != nil {
		return false, fmt.Errorf("complete delivery %s: %w", deliveryID, err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return false, nil
	}

	if err := insertAttemptTx(ctx, tx, payload.Attempt); err != nil {
		return false, err
	}

	// Atomically release Stage 2 deliveries waiting on this Stage 1 delivery, injecting DownloadURLs.
	if err := releaseDependentStagedTx(ctx, tx, deliveryID, payload.ArtifactURLs, nowStr); err != nil {
		return false, err
	}

	var ruleID sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT rule_id FROM deliveries WHERE id = ?`, deliveryID).Scan(&ruleID); err == nil && ruleID.Valid {
		_, _ = tx.ExecContext(ctx, `
			UPDATE rules
			SET consecutive_failures = 0, total_deliveries = total_deliveries + 1,
			    last_run_at = ?, updated_at = ?
			WHERE id = ?
		`, nowStr, nowStr, ruleID.String)
	}

	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// ScheduleRetry atomically transitions a running delivery back to pending with backoff and increments attempt_count.
func (s *Store) ScheduleRetry(ctx context.Context, deliveryID, owner string, nextAttemptAt time.Time, attempt domain.DeliveryAttempt) (bool, error) {
	now := formatTime(s.clock.Now())
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE deliveries
		SET status = ?, attempt_count = attempt_count + 1, next_attempt_at = ?,
		    lease_owner = '', lease_expires_at = NULL, heartbeat_at = NULL,
		    last_error_code = ?, last_error_msg = ?, updated_at = ?
		WHERE id = ? AND status = ? AND lease_owner = ?
	`,
		string(domain.DeliveryPending), formatTime(nextAttemptAt),
		attempt.ErrorCode, attempt.ErrorMessage, now,
		deliveryID, string(domain.DeliveryRunning), owner,
	)
	if err != nil {
		return false, fmt.Errorf("schedule retry %s: %w", deliveryID, err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return false, nil
	}
	if err := insertAttemptTx(ctx, tx, attempt); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// MarkFailed atomically transitions a running delivery to terminal failed, increments attempt_count,
// updates rule failure count, and atomically trips rule auto-pause if the threshold is reached.
func (s *Store) MarkFailed(ctx context.Context, deliveryID, owner string, attempt domain.DeliveryAttempt) (bool, AutoPauseTransition, error) {
	now := formatTime(s.clock.Now())
	var transition AutoPauseTransition

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return false, transition, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE deliveries
		SET status = ?, attempt_count = attempt_count + 1,
		    lease_owner = '', lease_expires_at = NULL, heartbeat_at = NULL,
		    last_error_code = ?, last_error_msg = ?, completed_at = ?, updated_at = ?
		WHERE id = ? AND status = ? AND lease_owner = ?
	`,
		string(domain.DeliveryFailed), attempt.ErrorCode, attempt.ErrorMessage, now, now,
		deliveryID, string(domain.DeliveryRunning), owner,
	)
	if err != nil {
		return false, transition, fmt.Errorf("mark failed %s: %w", deliveryID, err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return false, transition, nil
	}

	if err := insertAttemptTx(ctx, tx, attempt); err != nil {
		return false, transition, err
	}

	// Atomically cascade terminal failure to any Stage 2 staged deliveries depending on this delivery.
	_, _ = tx.ExecContext(ctx, `
		UPDATE deliveries
		SET status = ?, last_error_code = ?, last_error_msg = ?,
		    completed_at = ?, updated_at = ?
		WHERE depends_on_id = ? AND status = ?
	`, string(domain.DeliveryFailed), domain.ErrCodeStageDependencyFailed,
		"Upstream stage 1 storage delivery failed", now, now,
		deliveryID, string(domain.DeliveryStaged))

	var ruleID sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT rule_id FROM deliveries WHERE id = ?`, deliveryID).Scan(&ruleID); err == nil && ruleID.Valid {
		transition = recordRuleFailureTx(ctx, tx, ruleID.String, deliveryID, attempt.ErrorMessage, now)
	}

	if err := tx.Commit(); err != nil {
		return false, transition, err
	}
	return true, transition, nil
}

func recordRuleFailureTx(ctx context.Context, tx *sql.Tx, ruleID, deliveryID, rawReason, now string) AutoPauseTransition {
	var transition AutoPauseTransition
	_, _ = tx.ExecContext(ctx, `
		UPDATE rules
		SET consecutive_failures = consecutive_failures + 1,
		    total_deliveries = total_deliveries + 1,
		    last_run_at = ?, updated_at = ?
		WHERE id = ?
	`, now, now, ruleID)

	reason := rawReason
	if len(reason) > 240 {
		reason = reason[:240]
	}
	pauseRes, pauseErr := tx.ExecContext(ctx, `
		UPDATE rules
		SET enabled = 0, auto_paused_at = ?, auto_pause_reason = ?, updated_at = ?
		WHERE id = ? AND enabled = 1 AND auto_pause_enabled = 1 AND consecutive_failures >= auto_pause_threshold
	`, now, reason, now, ruleID)
	if pauseErr == nil {
		if tripped, _ := pauseRes.RowsAffected(); tripped > 0 {
			var name string
			var failures, threshold int
			_ = tx.QueryRowContext(ctx,
				`SELECT name, consecutive_failures, auto_pause_threshold FROM rules WHERE id = ?`,
				ruleID,
			).Scan(&name, &failures, &threshold)

			cancelRes, _ := tx.ExecContext(ctx, `
				UPDATE deliveries
				SET status = ?, last_error_code = 'ERR_RULE_AUTO_PAUSED',
				    last_error_msg = 'Rule auto-paused after consecutive failures',
				    completed_at = ?, updated_at = ?
				WHERE rule_id = ? AND status IN (?, ?) AND id != ?
			`, string(domain.DeliveryCanceled), now, now, ruleID,
				string(domain.DeliveryPending), string(domain.DeliveryStaged), deliveryID)
			canceledCount, _ := cancelRes.RowsAffected()

			// Record audit entry inside the same transaction so pause is always traceable.
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO audit_logs (id, actor, action, entity_type, entity_id, detail_json, created_at)
				VALUES (?, 'system', 'rule.auto_pause', 'rule', ?, ?, ?)
			`, domain.NewID("aud"), ruleID, marshalJSON(map[string]any{
				"consecutive_failures": failures,
				"threshold":            threshold,
				"reason":               reason,
				"canceled_deliveries":  canceledCount,
			}), now)

			transition = AutoPauseTransition{
				Triggered:           true,
				RuleID:              ruleID,
				RuleName:            name,
				ConsecutiveFailures: failures,
				Threshold:           threshold,
				Reason:              reason,
				CanceledDeliveries:  canceledCount,
			}
		}
	}
	return transition
}

// CancelDelivery cancels a pending or staged delivery and cascades cancellation to dependent staged rows.
func (s *Store) CancelDelivery(ctx context.Context, deliveryID, reason string) (bool, error) {
	now := formatTime(s.clock.Now())
	if reason == "" {
		reason = "Canceled by operator"
	}
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE deliveries
		SET status = ?, last_error_code = 'ERR_CANCELED', last_error_msg = ?,
		    completed_at = ?, updated_at = ?
		WHERE id = ? AND status IN (?, ?)
	`, string(domain.DeliveryCanceled), reason, now, now, deliveryID,
		string(domain.DeliveryPending), string(domain.DeliveryStaged))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return false, nil
	}

	_, _ = tx.ExecContext(ctx, `
		UPDATE deliveries
		SET status = ?, last_error_code = ?, last_error_msg = ?,
		    completed_at = ?, updated_at = ?
		WHERE depends_on_id = ? AND status = ?
	`, string(domain.DeliveryCanceled), domain.ErrCodeStageDependencyFailed,
		"Upstream stage 1 storage delivery was canceled", now, now,
		deliveryID, string(domain.DeliveryStaged))

	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// RetryDeliveryNow resets a failed or canceled delivery back to pending with a fresh retry budget (attempt_count = 0).
// Two-Stage invariants:
//   - Retrying a Stage 2 delivery directly while its upstream Stage 1 delivery has not succeeded is rejected with 409 Conflict.
//   - Retrying a Stage 1 delivery atomically resets its cascaded failed/canceled Stage 2 dependents back to staged.
func (s *Store) RetryDeliveryNow(ctx context.Context, deliveryID string) (bool, error) {
	now := formatTime(s.clock.Now())
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var status, lastErrCode, attJSON string
	var dependsOnID sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT status, depends_on_id, last_error_code, attachments_json FROM deliveries WHERE id = ?`, deliveryID).
		Scan(&status, &dependsOnID, &lastErrCode, &attJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if status != string(domain.DeliveryFailed) && status != string(domain.DeliveryCanceled) {
		return false, nil
	}
	var existingAtts []domain.AttachmentRecord
	_ = unmarshalJSON(attJSON, &existingAtts)
	if len(existingAtts) == 0 && (lastErrCode == domain.ErrCodeAttachmentMissing || lastErrCode == domain.ErrCodeAttachmentExpired) {
		return false, domain.ConflictError(
			"cannot retry a delivery that failed before attachments were captured; trigger a new rule run instead",
			map[string]any{"error_code": lastErrCode},
		)
	}
	if dependsOnID.Valid && dependsOnID.String != "" {
		var parentStatus string
		pErr := tx.QueryRowContext(ctx, `SELECT status FROM deliveries WHERE id = ?`, dependsOnID.String).Scan(&parentStatus)
		if pErr != nil || parentStatus != string(domain.DeliverySucceeded) {
			return false, domain.ConflictError(
				"cannot retry stage 2 delivery while upstream stage 1 delivery has not succeeded",
				map[string]any{"depends_on_id": dependsOnID.String, "upstream_status": parentStatus},
			)
		}
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE deliveries
		SET status = ?, attempt_count = 0, next_attempt_at = ?, lease_owner = '', lease_expires_at = NULL,
		    heartbeat_at = NULL, completed_at = NULL, updated_at = ?
		WHERE id = ? AND status IN (?, ?)
	`, string(domain.DeliveryPending), now, now, deliveryID,
		string(domain.DeliveryFailed), string(domain.DeliveryCanceled))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return false, nil
	}

	// Reset cascaded Stage 2 dependents back to staged so they await this Stage 1 retry.
	_, _ = tx.ExecContext(ctx, `
		UPDATE deliveries
		SET status = ?, attempt_count = 0, next_attempt_at = ?,
		    lease_owner = '', lease_expires_at = NULL, heartbeat_at = NULL,
		    last_error_code = '', last_error_msg = '', completed_at = NULL, updated_at = ?
		WHERE depends_on_id = ? AND status IN (?, ?)
	`, string(domain.DeliveryStaged), now, now, deliveryID,
		string(domain.DeliveryFailed), string(domain.DeliveryCanceled))

	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func releaseDependentStagedTx(ctx context.Context, tx *sql.Tx, parentID string, artifactURLs map[string]string, nowStr string) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, attachments_json FROM deliveries
		WHERE depends_on_id = ? AND status = ?
	`, parentID, string(domain.DeliveryStaged))
	if err != nil {
		return fmt.Errorf("query staged dependents of %s: %w", parentID, err)
	}
	type depRow struct {
		id         string
		attachJSON string
	}
	var deps []depRow
	for rows.Next() {
		var r depRow
		if scanErr := rows.Scan(&r.id, &r.attachJSON); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		deps = append(deps, r)
	}
	_ = rows.Close()
	if len(deps) == 0 {
		return nil
	}

	// Compute the unique URL when all artifactURLs entries refer to one artifact (e.g. keyed by both SHA and filename).
	uniqueURLs := make(map[string]struct{}, len(artifactURLs))
	var singleURL string
	for _, u := range artifactURLs {
		if strings.TrimSpace(u) != "" {
			uniqueURLs[u] = struct{}{}
			singleURL = u
		}
	}
	if len(uniqueURLs) != 1 {
		singleURL = ""
	}

	// Load parent attachments once in case a Stage 2 delivery has len(atts) == 0 and needs LinkOnly records synthesized.
	var parentAttachJSON string
	_ = tx.QueryRowContext(ctx, `SELECT attachments_json FROM deliveries WHERE id = ?`, parentID).Scan(&parentAttachJSON)
	parentAtts := unmarshalJSON(parentAttachJSON, []domain.AttachmentRecord{})

	for _, dep := range deps {
		atts := unmarshalJSON(dep.attachJSON, []domain.AttachmentRecord{})
		if len(artifactURLs) > 0 {
			if len(atts) == 0 {
				atts = synthesizeLinkOnlyAttachments(parentAtts, artifactURLs)
			} else {
				for i := range atts {
					if atts[i].DownloadURL != "" {
						continue
					}
					switch {
					// Match exact filename first so duplicate-SHA files with distinct delivered names get their own URL.
					case atts[i].DeliveredName != "" && artifactURLs[atts[i].DeliveredName] != "":
						atts[i].DownloadURL = artifactURLs[atts[i].DeliveredName]
					case atts[i].SourceName != "" && artifactURLs[atts[i].SourceName] != "":
						atts[i].DownloadURL = artifactURLs[atts[i].SourceName]
					case atts[i].BlobSHA256 != "" && artifactURLs[atts[i].BlobSHA256] != "":
						atts[i].DownloadURL = artifactURLs[atts[i].BlobSHA256]
					case atts[i].SHA256 != "" && artifactURLs[atts[i].SHA256] != "":
						atts[i].DownloadURL = artifactURLs[atts[i].SHA256]
					case len(atts) == 1 && singleURL != "":
						atts[i].DownloadURL = singleURL
					}
				}
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE deliveries
			SET status = ?, attachments_json = ?, next_attempt_at = ?, updated_at = ?
			WHERE id = ? AND status = ?
		`, string(domain.DeliveryPending), marshalJSON(atts), nowStr, nowStr,
			dep.id, string(domain.DeliveryStaged)); err != nil {
			return fmt.Errorf("release staged delivery %s: %w", dep.id, err)
		}
	}
	return nil
}

func synthesizeLinkOnlyAttachments(parentAtts []domain.AttachmentRecord, artifactURLs map[string]string) []domain.AttachmentRecord {
	var out []domain.AttachmentRecord
	seenURL := make(map[string]struct{})
	for _, pa := range parentAtts {
		var u string
		switch {
		case pa.DeliveredName != "" && artifactURLs[pa.DeliveredName] != "":
			u = artifactURLs[pa.DeliveredName]
		case pa.SourceName != "" && artifactURLs[pa.SourceName] != "":
			u = artifactURLs[pa.SourceName]
		case pa.BlobSHA256 != "" && artifactURLs[pa.BlobSHA256] != "":
			u = artifactURLs[pa.BlobSHA256]
		case pa.SHA256 != "" && artifactURLs[pa.SHA256] != "":
			u = artifactURLs[pa.SHA256]
		}
		if u == "" {
			continue
		}
		if _, dup := seenURL[u]; dup {
			continue
		}
		seenURL[u] = struct{}{}
		rec := pa
		rec.DownloadURL = u
		rec.LinkOnly = true
		out = append(out, rec)
	}
	if len(out) > 0 {
		return out
	}

	// Fallback when parent had no attachments_json records: synthesize deterministically from artifactURLs.
	urlToName := make(map[string]string)
	keys := make([]string, 0, len(artifactURLs))
	for k := range artifactURLs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		u := strings.TrimSpace(artifactURLs[k])
		if u == "" {
			continue
		}
		prev, exists := urlToName[u]
		// Prefer non-64-hex human filename keys over raw SHA-256 keys.
		if !exists || (len(prev) == 64 && len(k) != 64) {
			urlToName[u] = k
		}
	}
	urls := make([]string, 0, len(urlToName))
	for u := range urlToName {
		urls = append(urls, u)
	}
	sort.Strings(urls)
	for _, u := range urls {
		name := urlToName[u]
		if name == "" {
			name = "artifact"
		}
		out = append(out, domain.AttachmentRecord{
			SourceName:    name,
			DeliveredName: name,
			DownloadURL:   u,
			LinkOnly:      true,
			ContentType:   "application/octet-stream",
		})
	}
	return out
}

func insertAttemptTx(ctx context.Context, tx *sql.Tx, a domain.DeliveryAttempt) error {
	if a.ID == "" {
		a.ID = domain.NewID("att")
	}
	// Always allocate a monotonic attempt_number so manual RetryDeliveryNow (which resets attempt_count = 0)
	// never collides with prior delivery_attempts history.
	var nextNum int
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(attempt_number), 0) + 1 FROM delivery_attempts WHERE delivery_id = ?
	`, a.DeliveryID).Scan(&nextNum); err != nil {
		return err
	}
	if a.AttemptNumber < nextNum {
		a.AttemptNumber = nextNum
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO delivery_attempts (
			id, delivery_id, attempt_number, channel_id, channel_name, channel_driver,
			status, retryable, duration_ms, error_code, error_message,
			request_preview, response_summary_json, started_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		a.ID, a.DeliveryID, a.AttemptNumber, a.ChannelID, a.ChannelName, string(a.ChannelDriver),
		a.Status, boolToInt(a.Retryable), a.DurationMS, a.ErrorCode, a.ErrorMessage,
		a.RequestPreview, marshalJSON(a.ResponseSummary), formatTime(a.StartedAt), formatTime(a.FinishedAt),
	)
	return err
}

const selectDeliverySQL = `
	SELECT id, rule_id, action_id, channel_id, channel_category, channel_driver, channel_name,
	       trigger_kind, idempotency_key, status, stage, pipeline_group_id, depends_on_id,
	       priority, dry_run, plan_json,
	       attempt_count, max_attempts, next_attempt_at, lease_owner, lease_expires_at, heartbeat_at,
	       rendered_subject, rendered_body, attachments_json, last_error_code, last_error_msg,
	       external_id, created_at, updated_at, completed_at
	FROM deliveries`

func scanDeliveryRow(row interface{ Scan(dest ...any) error }) (domain.Delivery, error) {
	var d domain.Delivery
	var ruleID, actionID, channelID, dependsOnID sql.NullString
	var cat, driver, trigger, status string
	var dryRun int
	var planJSON, attachJSON string
	var nextAttempt, createdAt, updatedAt string
	var leaseExp, heartbeat, completed sql.NullString

	err := row.Scan(
		&d.ID, &ruleID, &actionID, &channelID, &cat, &driver, &d.ChannelName,
		&trigger, &d.IdempotencyKey, &status, &d.Stage, &d.PipelineGroupID, &dependsOnID,
		&d.Priority, &dryRun, &planJSON,
		&d.AttemptCount, &d.MaxAttempts, &nextAttempt, &d.LeaseOwner, &leaseExp, &heartbeat,
		&d.RenderedSubject, &d.RenderedBody, &attachJSON, &d.LastErrorCode, &d.LastErrorMsg,
		&d.ExternalID, &createdAt, &updatedAt, &completed,
	)
	if err != nil {
		return d, err
	}
	if ruleID.Valid {
		d.RuleID = &ruleID.String
	}
	if actionID.Valid {
		d.ActionID = &actionID.String
	}
	if channelID.Valid {
		d.ChannelID = &channelID.String
	}
	if dependsOnID.Valid {
		d.DependsOnID = &dependsOnID.String
	}
	d.ChannelCategory = domain.ChannelCategory(cat)
	d.ChannelDriver = domain.ChannelDriver(driver)
	d.TriggerKind = domain.TriggerKind(trigger)
	d.Status = domain.DeliveryStatus(status)
	d.DryRun = dryRun != 0
	d.Plan = unmarshalJSON(planJSON, domain.DeliveryPlan{})
	d.Attachments = unmarshalJSON(attachJSON, []domain.AttachmentRecord{})
	d.NextAttemptAt = parseTime(nextAttempt)
	d.LeaseExpiresAt = parseTimePtr(leaseExp)
	d.HeartbeatAt = parseTimePtr(heartbeat)
	d.CreatedAt = parseTime(createdAt)
	d.UpdatedAt = parseTime(updatedAt)
	d.CompletedAt = parseTimePtr(completed)
	return d, nil
}

func (s *Store) GetDelivery(ctx context.Context, id string) (domain.Delivery, error) {
	d, err := scanDeliveryRow(s.readDB.QueryRowContext(ctx, selectDeliverySQL+" WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, domain.NotFoundError("delivery", id)
	}
	return d, err
}

func (s *Store) GetDeliveryByIdempotencyKey(ctx context.Context, key string) (domain.Delivery, error) {
	d, err := scanDeliveryRow(s.readDB.QueryRowContext(ctx, selectDeliverySQL+" WHERE idempotency_key = ?", key))
	if errors.Is(err, sql.ErrNoRows) {
		return d, domain.NotFoundError("delivery", key)
	}
	return d, err
}

// ListDeliveriesByRuleAndIdempotencySuffix returns deliveries belonging to ruleID whose
// idempotency_key matches the planner's "<ruleID>:<actionID>:<suffix>" pattern (e.g. suffix "idem:<key>").
func (s *Store) ListDeliveriesByRuleAndIdempotencySuffix(ctx context.Context, ruleID, suffix string) ([]domain.Delivery, error) {
	ruleID = strings.TrimSpace(ruleID)
	suffix = strings.TrimSpace(suffix)
	if ruleID == "" || suffix == "" {
		return []domain.Delivery{}, nil
	}
	likePattern := escapeSQLLike(ruleID) + ":%:" + escapeSQLLike(suffix)
	rows, err := s.readDB.QueryContext(
		ctx,
		selectDeliverySQL+` WHERE rule_id = ? AND idempotency_key LIKE ? ESCAPE '\' ORDER BY stage ASC, created_at ASC, id ASC`,
		ruleID,
		likePattern,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.Delivery, 0)
	prefix := ruleID + ":"
	for rows.Next() {
		d, scanErr := scanDeliveryRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		rest, ok := strings.CutPrefix(d.IdempotencyKey, prefix)
		if !ok {
			continue
		}
		_, tail, ok := strings.Cut(rest, ":")
		if !ok || tail != suffix {
			continue
		}
		items = append(items, d)
	}
	return items, rows.Err()
}

func escapeSQLLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func (s *Store) ListDeliveries(ctx context.Context, status, ruleID string, limit, offset int) ([]domain.Delivery, int, error) {
	return s.ListDeliveriesSearch(ctx, status, ruleID, "", limit, offset)
}

func (s *Store) ListDeliveriesSearch(ctx context.Context, status, ruleID, q string, limit, offset int, codes ...string) ([]domain.Delivery, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where := " WHERE 1=1"
	var args []any
	if status != "" {
		where += " AND status = ?"
		args = append(args, status)
	}
	if ruleID != "" {
		where += " AND rule_id = ?"
		args = append(args, ruleID)
	}
	if len(codes) > 0 && codes[0] != "" {
		where += " AND last_error_code = ?"
		args = append(args, codes[0])
	}
	if trimmed := strings.TrimSpace(q); trimmed != "" {
		like := "%" + trimmed + "%"
		where += " AND (id LIKE ? OR channel_name LIKE ? OR rendered_subject LIKE ? OR last_error_code LIKE ? OR last_error_msg LIKE ? OR plan_json LIKE ? OR attachments_json LIKE ?)"
		args = append(args, like, like, like, like, like, like, like)
	}

	var total int
	if err := s.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM deliveries"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.readDB.QueryContext(ctx, selectDeliverySQL+where+" ORDER BY created_at DESC LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.Delivery, 0)
	for rows.Next() {
		d, scanErr := scanDeliveryRow(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		items = append(items, d)
	}
	return items, total, rows.Err()
}

func (s *Store) ListDeliveryAttempts(ctx context.Context, deliveryID string) ([]domain.DeliveryAttempt, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, delivery_id, attempt_number, channel_id, channel_name, channel_driver,
		       status, retryable, duration_ms, error_code, error_message,
		       request_preview, response_summary_json, started_at, finished_at
		FROM delivery_attempts
		WHERE delivery_id = ?
		ORDER BY attempt_number ASC
	`, deliveryID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.DeliveryAttempt, 0)
	for rows.Next() {
		var a domain.DeliveryAttempt
		var driver, respJSON, started, finished string
		var retryable int
		if err := rows.Scan(
			&a.ID, &a.DeliveryID, &a.AttemptNumber, &a.ChannelID, &a.ChannelName, &driver,
			&a.Status, &retryable, &a.DurationMS, &a.ErrorCode, &a.ErrorMessage,
			&a.RequestPreview, &respJSON, &started, &finished,
		); err != nil {
			return nil, err
		}
		a.ChannelDriver = domain.ChannelDriver(driver)
		a.Retryable = retryable != 0
		a.ResponseSummary = unmarshalJSON(respJSON, map[string]any{})
		a.StartedAt = parseTime(started)
		a.FinishedAt = parseTime(finished)
		items = append(items, a)
	}
	return items, rows.Err()
}

func (s *Store) QueueStats(ctx context.Context) (QueueStats, error) {
	var st QueueStats
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT status, attempt_count, COUNT(*)
		FROM deliveries
		GROUP BY status, CASE WHEN attempt_count > 0 THEN 1 ELSE 0 END
	`)
	if err != nil {
		return st, err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var status string
		var attempts, count int
		if err := rows.Scan(&status, &attempts, &count); err != nil {
			return st, err
		}
		switch domain.DeliveryStatus(status) {
		case domain.DeliveryStaged:
			st.Staged += count
		case domain.DeliveryPending:
			if attempts > 0 {
				st.Retrying += count
			} else {
				st.Pending += count
			}
		case domain.DeliveryRunning:
			st.Running += count
		case domain.DeliverySucceeded:
			st.Succeeded += count
		case domain.DeliveryFailed:
			st.Failed += count
		case domain.DeliveryCanceled:
			st.Canceled += count
		}
	}

	var oldestDue sql.NullString
	now := s.clock.Now()
	if err := s.readDB.QueryRowContext(ctx, `
		SELECT MIN(next_attempt_at) FROM deliveries WHERE status = ? AND next_attempt_at <= ?
	`, string(domain.DeliveryPending), formatTime(now)).Scan(&oldestDue); err == nil && oldestDue.Valid {
		age := now.Sub(parseTime(oldestDue.String)).Seconds()
		if age > 0 {
			st.BacklogSec = age
		}
	}

	var nextDue sql.NullString
	if err := s.readDB.QueryRowContext(ctx, `
		SELECT MIN(next_attempt_at) FROM deliveries WHERE status = ?
	`, string(domain.DeliveryPending)).Scan(&nextDue); err == nil && nextDue.Valid {
		st.NextAttemptAt = parseTimePtr(nextDue)
	}

	return st, nil
}
