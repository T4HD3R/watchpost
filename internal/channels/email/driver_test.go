package email

import (
	"bufio"
	"context"
	"mime"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

type mockSMTPServer struct {
	addr     string
	port     int
	listener net.Listener

	mu           sync.Mutex
	authCount    int
	mailCount    int
	lastMailFrom string
	lastRcptTo   []string
	lastData     string
}

func startMockSMTPServer(t *testing.T) *mockSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	srv := &mockSMTPServer{
		addr:     "127.0.0.1",
		port:     port,
		listener: ln,
	}
	t.Cleanup(func() { _ = ln.Close() })

	go srv.acceptLoop()
	return srv
}

func (s *mockSMTPServer) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn)
	}
}

func (s *mockSMTPServer) handleConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_, _ = conn.Write([]byte("220 localhost ESMTP mock ready\r\n"))

	reader := bufio.NewReader(conn)
	inData := false
	var dataBuf strings.Builder

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		if inData {
			if line == ".\r\n" || line == ".\n" {
				inData = false
				s.mu.Lock()
				s.mailCount++
				s.lastData = dataBuf.String()
				s.mu.Unlock()
				dataBuf.Reset()
				_, _ = conn.Write([]byte("250 2.0.0 Ok: queued as mock-msg-1\r\n"))
				continue
			}
			dataBuf.WriteString(line)
			continue
		}

		trimmed := strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(trimmed)
		switch {
		case strings.HasPrefix(upper, "EHLO "), strings.HasPrefix(upper, "HELO "):
			_, _ = conn.Write([]byte("250-localhost\r\n250-AUTH CRAM-MD5 PLAIN LOGIN\r\n250 8BITMIME\r\n"))
		case strings.HasPrefix(upper, "AUTH CRAM-MD5"):
			s.mu.Lock()
			s.authCount++
			s.mu.Unlock()
			// Base64-encoded challenge "<12345.67890@localhost>"
			_, _ = conn.Write([]byte("334 PDEyMzQ1LjY3ODkwQGxvY2FsaG9zdD4=\r\n"))
			if _, err := reader.ReadString('\n'); err != nil {
				return
			}
			_, _ = conn.Write([]byte("235 2.7.0 Authentication successful\r\n"))
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			s.mu.Lock()
			s.authCount++
			s.mu.Unlock()
			if strings.TrimSpace(trimmed[len("AUTH PLAIN"):]) == "" {
				_, _ = conn.Write([]byte("334 \r\n"))
				if _, err := reader.ReadString('\n'); err != nil {
					return
				}
			}
			_, _ = conn.Write([]byte("235 2.7.0 Authentication successful\r\n"))
		case strings.HasPrefix(upper, "MAIL FROM:"):
			s.mu.Lock()
			s.lastMailFrom = strings.TrimSpace(trimmed[len("MAIL FROM:"):])
			s.lastRcptTo = nil
			s.mu.Unlock()
			_, _ = conn.Write([]byte("250 2.1.0 Ok\r\n"))
		case strings.HasPrefix(upper, "RCPT TO:"):
			s.mu.Lock()
			s.lastRcptTo = append(s.lastRcptTo, strings.TrimSpace(trimmed[len("RCPT TO:"):]))
			s.mu.Unlock()
			_, _ = conn.Write([]byte("250 2.1.5 Ok\r\n"))
		case upper == "DATA":
			inData = true
			_, _ = conn.Write([]byte("354 End data with <CR><LF>.<CR><LF>\r\n"))
		case upper == "RSET", upper == "NOOP":
			_, _ = conn.Write([]byte("250 2.0.0 Ok\r\n"))
		case upper == "QUIT":
			_, _ = conn.Write([]byte("221 2.0.0 Bye\r\n"))
			return
		default:
			_, _ = conn.Write([]byte("250 Ok\r\n"))
		}
	}
}

func TestSMTPDriverTestHonorsTestRecipient(t *testing.T) {
	ctx := context.Background()
	smtpSrv := startMockSMTPServer(t)

	drv := &SMTPDriver{ssrf: security.NewSSRFPolicy(true, nil)}
	ch := domain.Channel{
		ID:       "chn_smtp_1",
		Name:     "Primary Relay",
		Category: domain.CategoryEmail,
		Driver:   domain.DriverSMTP,
		Enabled:  true,
	}

	baseCfg := map[string]any{
		"host":            smtpSrv.addr,
		"port":            smtpSrv.port,
		"username":        "relay@example.com",
		"password":        "secret",
		"use_ssl":         false,
		"starttls":        false,
		"timeout_seconds": 5,
	}

	// 1. Without test_recipient: performs TCP/EHLO/AUTH check only (0 emails sent).
	detailConn, err := drv.Test(ctx, ch, baseCfg)
	if err != nil {
		t.Fatalf("SMTP Test() without test_recipient failed: %v", err)
	}
	if detailConn["status"] != "connected" || detailConn["live_tested"] != true {
		t.Fatalf("unexpected connectivity detail: %+v", detailConn)
	}
	smtpSrv.mu.Lock()
	if smtpSrv.mailCount != 0 {
		smtpSrv.mu.Unlock()
		t.Fatalf("expected 0 emails sent when test_recipient is empty, got %d", smtpSrv.mailCount)
	}
	smtpSrv.mu.Unlock()

	// 2. With non-empty test_recipient: sends an actual lightweight test email to that address.
	liveCfg := map[string]any{
		"host":            smtpSrv.addr,
		"port":            smtpSrv.port,
		"username":        "relay@example.com",
		"password":        "secret",
		"use_ssl":         false,
		"starttls":        false,
		"timeout_seconds": 5,
		"test_recipient":  "qa-recipient@example.com",
	}
	detailSend, err := drv.Test(ctx, ch, liveCfg)
	if err != nil {
		t.Fatalf("SMTP Test() with test_recipient failed: %v", err)
	}
	if detailSend["status"] != "ok" || detailSend["live_tested"] != true || detailSend["recipient"] != "qa-recipient@example.com" {
		t.Fatalf("unexpected live test detail: %+v", detailSend)
	}

	smtpSrv.mu.Lock()
	mailCount := smtpSrv.mailCount
	authCount := smtpSrv.authCount
	rcpts := append([]string(nil), smtpSrv.lastRcptTo...)
	rawData := smtpSrv.lastData
	smtpSrv.mu.Unlock()

	if mailCount != 1 {
		t.Fatalf("expected 1 test email delivered, got %d", mailCount)
	}
	if authCount < 1 {
		t.Fatalf("expected SMTP AUTH PLAIN to be negotiated, got authCount=%d", authCount)
	}
	if len(rcpts) != 1 || !strings.Contains(rcpts[0], "qa-recipient@example.com") {
		t.Fatalf("expected RCPT TO qa-recipient@example.com, got %v", rcpts)
	}
	parsedMsg, err := mail.ReadMessage(strings.NewReader(rawData))
	if err != nil {
		t.Fatalf("failed to parse delivered RFC 5322 message: %v", err)
	}
	decodedSubj, err := (&mime.WordDecoder{}).DecodeHeader(parsedMsg.Header.Get("Subject"))
	if err != nil {
		t.Fatalf("failed to decode Subject header: %v", err)
	}
	if decodedSubj != "Watchpost connectivity test — Primary Relay" {
		t.Fatalf("unexpected decoded Subject: %q", decodedSubj)
	}
	if !strings.Contains(rawData, "This is a live connectivity test from Watchpost channel") {
		t.Fatalf("expected test email body in DATA, got:\n%s", rawData)
	}

	// 3. Verify SSRF guard remains enforced on test_recipient path when private hosts are disallowed.
	strictDrv := &SMTPDriver{ssrf: security.NewSSRFPolicy(false, nil)}
	if _, err := strictDrv.Test(ctx, ch, liveCfg); err == nil {
		t.Fatal("expected SSRF policy to block loopback SMTP test when AllowPrivate=false")
	}
}
