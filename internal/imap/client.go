// Package imap implements the minimal IMAP4rev1 client used by MailLens.
//
// The client logs in to Gmail, selects INBOX, lists unseen messages and
// fetches their headers and bodies. It uses only the standard library and
// keeps no state between calls beyond the connection itself.
package imap

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/gmail"
)

const (
	// defaultTimeout bounds every network operation when Options.Timeout is zero.
	defaultTimeout = 30 * time.Second
	// defaultPort is the implicit TLS port used by Gmail.
	defaultPort = 993
	// maxLiteralBytes protects the reader from an oversized server literal.
	maxLiteralBytes = 1 << 20
	// maxBodyBytes bounds one partial body fetch. Marketing mail often hides
	// the real text behind a long style block, so the window must cover the
	// HTML part; the text sent to the model is cut later by body_chars.
	maxBodyBytes = 131072
)

// Options configures a Gmail IMAP connection.
type Options struct {
	// Host is the IMAP server host name, for example imap.gmail.com.
	Host string
	// Port is the TCP port; zero selects 993.
	Port int
	// Email is the full Gmail address used in LOGIN.
	Email string
	// Password is a Gmail app password.
	Password string
	// Timeout bounds every network operation; zero selects 30 seconds.
	Timeout time.Duration
}

// Client is a minimal IMAP4rev1 client bound to one mailbox connection.
//
// The client implements the IMAP contract from ARCHITECTURE.md. Calls are
// serialized internally, so the methods may be used from different
// goroutines, but a command waits for the previous one to finish. A canceled
// command desynchronizes the stream: the client then reports itself unusable
// and must be closed and redialed instead of reused.
type Client struct {
	conn         net.Conn
	reader       *bufio.Reader
	timeout      time.Duration
	accountEmail string

	mu     sync.Mutex
	tag    int
	closed bool
	// broken reports the stream is desynchronized after an interrupted
	// command; the client must be closed and redialed instead of reused.
	broken atomic.Bool
}

var _ interface {
	SelectINBOX(context.Context) (string, error)
	SearchUnseenSince(context.Context, time.Time) ([]string, error)
	Fetch(context.Context, string) (domain.Message, error)
	Close() error
} = (*Client)(nil)

// Dial opens a TLS connection to the IMAP server and logs in with the
// supplied credentials.
//
// A zero Port selects 993 and a zero Timeout selects 30 seconds. The context
// bounds the TCP dial and the TLS handshake; command deadlines additionally
// respect ctx deadlines. The returned client must be closed by the caller.
//
// Dial returns an error when the options are incomplete, the network
// connection fails, the server greeting is not OK or PREAUTH, or LOGIN is
// rejected.
func Dial(ctx context.Context, opts Options) (*Client, error) {
	host := strings.TrimSpace(opts.Host)
	if host == "" {
		return nil, errors.New("imap: dial: empty host")
	}
	port := opts.Port
	if port == 0 {
		port = defaultPort
	}
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("imap: dial: invalid port %d", port)
	}
	if strings.TrimSpace(opts.Email) == "" {
		return nil, errors.New("imap: dial: empty email")
	}
	if opts.Password == "" {
		return nil, errors.New("imap: dial: empty password")
	}
	if strings.ContainsAny(opts.Email, "\r\n\x00") || strings.ContainsAny(opts.Password, "\r\n\x00") {
		return nil, errors.New("imap: dial: credentials contain forbidden characters")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: timeout}
	raw, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("imap: dial %s: %w", addr, err)
	}
	deadline := time.Now().Add(timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err := raw.SetDeadline(deadline); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("imap: dial %s: %w", addr, err)
	}
	tlsConn := tls.Client(raw, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("imap: tls handshake %s: %w", addr, err)
	}
	client := newClient(tlsConn, timeout)
	preauth, err := client.greet(ctx)
	if err != nil {
		_ = client.conn.Close()
		return nil, err
	}
	if !preauth {
		if err := client.login(ctx, opts.Email, opts.Password); err != nil {
			_ = client.conn.Close()
			return nil, err
		}
	}
	client.accountEmail = strings.TrimSpace(opts.Email)
	return client, nil
}

// newClient wraps an established connection for protocol tests. Dial adds TLS
// and authentication on top of it.
func newClient(conn net.Conn, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return &Client{conn: conn, reader: bufio.NewReader(conn), timeout: timeout}
}

// greet validates the server greeting and reports whether the session is
// already authenticated (PREAUTH).
func (c *Client) greet(ctx context.Context) (bool, error) {
	if err := c.conn.SetDeadline(c.deadline(ctx)); err != nil {
		return false, fmt.Errorf("imap: greeting: %w", err)
	}
	response, err := c.readResponse()
	if err != nil {
		return false, fmt.Errorf("imap: greeting: %w", err)
	}
	fields := strings.Fields(response.text)
	if len(fields) < 2 || fields[0] != "*" {
		return false, fmt.Errorf("imap: greeting: unexpected response %q", response.text)
	}
	switch strings.ToUpper(fields[1]) {
	case "OK":
		return false, nil
	case "PREAUTH":
		return true, nil
	default:
		return false, fmt.Errorf("imap: greeting: server said %s", strings.Join(fields[1:], " "))
	}
}

// login authenticates with quoted IMAP strings. Dial already rejected
// CR/LF in the credentials; quote credentials defensively as separate errors
// so direct tests get a clear message.
func (c *Client) login(ctx context.Context, email, password string) error {
	emailArg, err := quoteArg(email)
	if err != nil {
		return fmt.Errorf("imap: login: email: %w", err)
	}
	passwordArg, err := quoteArg(password)
	if err != nil {
		return fmt.Errorf("imap: login: password: %w", err)
	}
	if _, err := c.command(ctx, "LOGIN %s %s", emailArg, passwordArg); err != nil {
		return fmt.Errorf("imap: login: %w", err)
	}
	return nil
}

// SelectINBOX selects INBOX and returns its UIDVALIDITY value.
//
// The value comes from the untagged "* OK [UIDVALIDITY n]" response. A server
// that selects INBOX without reporting UIDVALIDITY produces an error because
// the caller cannot safely reuse its processed-message journal.
func (c *Client) SelectINBOX(ctx context.Context) (string, error) {
	responses, err := c.command(ctx, "SELECT INBOX")
	if err != nil {
		return "", fmt.Errorf("imap: select inbox: %w", err)
	}
	if uidValidity, ok := findUIDValidity(responses); ok {
		return uidValidity, nil
	}
	return "", errors.New("imap: select inbox: no UIDVALIDITY in response")
}

// SearchUnseenSince returns the UIDs of unseen messages received on or after
// since. The IMAP date granularity is one day, so the time of day is ignored.
func (c *Client) SearchUnseenSince(ctx context.Context, since time.Time) ([]string, error) {
	stamp := since.Format("02-Jan-2006")
	responses, err := c.command(ctx, `UID SEARCH UNSEEN SINCE "%s"`, stamp)
	if err != nil {
		return nil, fmt.Errorf("imap: search unseen since %s: %w", stamp, err)
	}
	return parseSearch(responses), nil
}

// Fetch returns one message with decoded headers and a readable body.
//
// The body is requested with BODY.PEEK[]<0.131072>, so the server sends at
// most maxBodyBytes and the message stays unread. Headers come from a
// separate BODY.PEEK[HEADER.FIELDS ...] request. The returned body is
// whitespace normalized but not shortened further.
func (c *Client) Fetch(ctx context.Context, uid string) (domain.Message, error) {
	var message domain.Message
	if !isDigits(uid) {
		return message, fmt.Errorf("imap: fetch %s: invalid uid", uid)
	}
	headerCommand := fmt.Sprintf(
		"UID FETCH %s (X-GM-MSGID BODY.PEEK[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)])", uid)
	headerData, headerResponses, err := c.fetchLiteral(ctx, headerCommand)
	if err != nil && isServerRejection(err) {
		// Non-Gmail servers reject the vendor fetch item. The headers are
		// still useful, so retry without it and fall back to a search link.
		plainCommand := fmt.Sprintf(
			"UID FETCH %s (BODY.PEEK[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)])", uid)
		headerData, headerResponses, err = c.fetchLiteral(ctx, plainCommand)
	}
	if err != nil {
		return message, fmt.Errorf("imap: fetch %s: %w", uid, err)
	}
	bodyCommand := fmt.Sprintf("UID FETCH %s (BODY.PEEK[]<0.%d>)", uid, maxBodyBytes)
	bodyData, _, err := c.fetchLiteral(ctx, bodyCommand)
	if err != nil {
		return message, fmt.Errorf("imap: fetch %s: %w", uid, err)
	}
	if len(bodyData) > maxBodyBytes {
		bodyData = bodyData[:maxBodyBytes]
	}

	headers, _ := splitEntity(headerData)
	subject := decodeHeader(headers.Get("Subject"))
	if subject == "" {
		subject = domain.NoSubject
	}
	rawDate := decodeHeader(headers.Get("Date"))
	var date time.Time
	if rawDate != "" {
		if parsed, parseErr := mail.ParseDate(rawDate); parseErr == nil {
			date = parsed
		}
	}
	messageID := strings.Trim(decodeHeader(headers.Get("Message-ID")), "<> \t\r\n")
	from := decodeHeader(headers.Get("From"))
	link := gmail.SearchLink(gmail.SearchQuery(messageID, subject, from), c.accountEmail)
	gmailID := ""
	if id := parseGmailID(headerResponses); id != 0 {
		gmailID = gmail.HexID(id)
		link = gmail.DirectLink(gmailID, c.accountEmail)
	}
	message = domain.Message{
		UID:       uid,
		MessageID: messageID,
		From:      from,
		Subject:   subject,
		Date:      date,
		DateRaw:   rawDate,
		Body:      extractBody(bodyData),
		Link:      link,
		GmailID:   gmailID,
	}
	return message, nil
}

// GmailRefs resolves the direct Gmail reference of already stored UIDs.
//
// It upgrades links saved before MailLens kept X-GM-MSGID: one FETCH command
// asks for the identifier of every UID, so the digest run does not pay a round
// trip per card. UIDs the server does not know are simply absent from the
// result. The caller treats an error as a transient network failure: the run
// continues, the old links stay, and the next run retries.
func (c *Client) GmailRefs(ctx context.Context, uids []string) (map[string]gmail.Ref, error) {
	unique := make([]string, 0, len(uids))
	seen := make(map[string]bool, len(uids))
	for _, raw := range uids {
		uid := strings.TrimSpace(raw)
		if uid == "" || seen[uid] {
			continue
		}
		if !isDigits(uid) {
			return nil, fmt.Errorf("imap: gmail ids: invalid uid %q", uid)
		}
		seen[uid] = true
		unique = append(unique, uid)
	}
	refs := make(map[string]gmail.Ref, len(unique))
	for start := 0; start < len(unique); start += gmailIDBatch {
		end := start + gmailIDBatch
		if end > len(unique) {
			end = len(unique)
		}
		responses, err := c.command(ctx, "UID FETCH %s (X-GM-MSGID)", strings.Join(unique[start:end], ","))
		if err != nil {
			// Keep the batches that already resolved: the caller can still
			// upgrade those links and retry the rest on the next run.
			return refs, fmt.Errorf("imap: gmail ids: %w", err)
		}
		for uid, id := range parseGmailRefs(responses) {
			hex := gmail.HexID(id)
			refs[uid] = gmail.Ref{ID: hex, Link: gmail.DirectLink(hex, c.accountEmail)}
		}
	}
	return refs, nil
}

// Close sends a best-effort LOGOUT and closes the connection.
//
// Close is idempotent. Later commands fail with a "closed" error. A write
// failure during LOGOUT is ignored because the connection is being dropped
// anyway; the error from net.Conn.Close is returned.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	_ = c.conn.SetWriteDeadline(time.Now().Add(time.Second))
	c.tag++
	_, _ = io.WriteString(c.conn, "a"+strconv.Itoa(c.tag)+" LOGOUT\r\n")
	return c.conn.Close()
}

// fetchLiteral runs one FETCH command and returns the first literal payload
// together with the untagged responses.
//
// The responses carry fetch metadata such as X-GM-MSGID that is not part of
// the literal, so Fetch can turn it into a direct Gmail link.
func (c *Client) fetchLiteral(ctx context.Context, command string) ([]byte, []response, error) {
	responses, err := c.command(ctx, "%s", command)
	if err != nil {
		return nil, nil, err
	}
	for _, response := range responses {
		fields := strings.Fields(response.text)
		if len(fields) >= 3 && fields[0] == "*" && strings.EqualFold(fields[2], "FETCH") && len(response.literals) > 0 {
			return response.literals[0], responses, nil
		}
	}
	return nil, nil, errors.New("no FETCH literal in response")
}

// parseGmailID returns the X-GM-MSGID value from FETCH responses, or zero when
// the server did not send one.
func parseGmailID(responses []response) uint64 {
	for _, response := range responses {
		match := gmailIDPattern.FindStringSubmatch(response.text)
		if match == nil {
			continue
		}
		id, err := strconv.ParseUint(match[1], 10, 64)
		if err == nil {
			return id
		}
	}
	return 0
}

// parseGmailRefs maps every UID in a FETCH response to its X-GM-MSGID value.
//
// A batched UID FETCH returns one untagged response per message with both the
// UID and the vendor item, so the two matches are read from the same text.
// Responses without either value are ignored instead of aborting the batch.
func parseGmailRefs(responses []response) map[string]uint64 {
	refs := make(map[string]uint64, len(responses))
	for _, response := range responses {
		uidMatch := fetchUIDPattern.FindStringSubmatch(response.text)
		idMatch := gmailIDPattern.FindStringSubmatch(response.text)
		if uidMatch == nil || idMatch == nil {
			continue
		}
		id, err := strconv.ParseUint(idMatch[1], 10, 64)
		if err != nil {
			continue
		}
		refs[uidMatch[1]] = id
	}
	return refs
}

// isServerRejection reports whether the error is a NO or BAD reply, which is
// how an IMAP server rejects an unsupported vendor fetch item.
func isServerRejection(err error) bool {
	var rejection *serverError
	return errors.As(err, &rejection) &&
		(rejection.status == "NO" || rejection.status == "BAD")
}

// response is one complete IMAP response. A response with a literal is stored
// as its text (with the "{n}" marker) plus the literal payloads in order.
type response struct {
	text     string
	literals [][]byte
}

// command sends a tagged command and collects untagged responses until the
// matching tagged response arrives. Server NO, BAD and BYE responses become
// errors carrying the server text.
func (c *Client) command(ctx context.Context, format string, args ...any) ([]response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errors.New("client is closed")
	}
	if c.broken.Load() {
		return nil, errors.New("imap: connection is unusable after an interrupted command")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	command := fmt.Sprintf(format, args...)
	if strings.ContainsAny(command, "\r\n") {
		return nil, errors.New("command contains forbidden characters")
	}
	if err := c.conn.SetDeadline(c.deadline(ctx)); err != nil {
		return nil, err
	}
	c.tag++
	tag := "a" + strconv.Itoa(c.tag)
	if _, err := io.WriteString(c.conn, tag+" "+command+"\r\n"); err != nil {
		return nil, err
	}
	// Interrupt a blocking read as soon as the context is canceled. The
	// unread tail of the response would desynchronize the stream, so the
	// connection is marked broken and must be redialed, never reused.
	done := make(chan struct{})
	if ctx.Done() != nil {
		go func() {
			select {
			case <-ctx.Done():
				c.broken.Store(true)
				_ = c.conn.SetDeadline(time.Now())
			case <-done:
			}
		}()
	}
	defer close(done)
	var responses []response
	for {
		item, err := c.readResponse()
		if err != nil {
			if ctx.Err() != nil {
				c.broken.Store(true)
			}
			return nil, err
		}
		fields := strings.Fields(item.text)
		if len(fields) == 0 {
			return nil, errors.New("empty response")
		}
		if fields[0] == tag {
			if len(fields) < 2 {
				return nil, fmt.Errorf("malformed tagged response %q", item.text)
			}
			switch status := strings.ToUpper(fields[1]); status {
			case "OK":
				return responses, nil
			case "NO", "BAD":
				return nil, &serverError{status: status, text: strings.Join(fields[2:], " ")}
			default:
				return nil, fmt.Errorf("unexpected tagged status %q", status)
			}
		}
		switch fields[0] {
		case "*":
			if len(fields) >= 2 {
				switch status := strings.ToUpper(fields[1]); status {
				case "NO", "BAD", "BYE":
					return nil, &serverError{status: status, text: strings.Join(fields[2:], " ")}
				}
			}
			responses = append(responses, item)
		case "+":
			return nil, errors.New("unexpected continuation response")
		default:
			return nil, fmt.Errorf("unexpected response %q", item.text)
		}
	}
}

// readResponse reads one logical IMAP response. Lines ending in a literal
// marker are followed by exactly that many bytes, and the response continues
// on the next line after the payload.
func (c *Client) readResponse() (response, error) {
	var result response
	var text strings.Builder
	for {
		line, err := c.reader.ReadString('\n')
		if err != nil {
			return response{}, err
		}
		line = strings.TrimSuffix(line, "\n")
		line = strings.TrimSuffix(line, "\r")
		size, hasLiteral := literalSize(line)
		if !hasLiteral {
			text.WriteString(line)
			break
		}
		if size > maxLiteralBytes {
			return response{}, fmt.Errorf("literal of %d bytes exceeds limit", size)
		}
		payload := make([]byte, size)
		if _, err := io.ReadFull(c.reader, payload); err != nil {
			return response{}, err
		}
		result.literals = append(result.literals, payload)
		text.WriteString(line)
	}
	result.text = text.String()
	return result, nil
}

// deadline combines the per-command timeout with the context deadline,
// choosing whichever comes first.
func (c *Client) deadline(ctx context.Context) time.Time {
	deadline := time.Now().Add(c.timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		return ctxDeadline
	}
	return deadline
}

// serverError is a NO/BAD/BYE response returned by the server.
type serverError struct {
	status string
	text   string
}

// Error renders the status and the server-provided explanation.
func (e *serverError) Error() string {
	if e.text == "" {
		return "server returned " + e.status
	}
	return "server returned " + e.status + ": " + e.text
}

// quoteArg encodes one IMAP quoted string, escaping backslashes and quotes.
// CR, LF and NUL are rejected to prevent command injection.
func quoteArg(value string) (string, error) {
	if strings.ContainsAny(value, "\r\n\x00") {
		return "", errors.New("value contains forbidden characters")
	}
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return `"` + value + `"`, nil
}

// literalSize returns the byte count when line ends with an IMAP literal
// marker such as "{123}" or "{123+}".
func literalSize(line string) (int, bool) {
	match := literalPattern.FindStringSubmatch(line)
	if match == nil {
		return 0, false
	}
	size, err := strconv.Atoi(match[1])
	if err != nil || size < 0 {
		return 0, false
	}
	return size, true
}

// findUIDValidity extracts the UIDVALIDITY response code from untagged
// SELECT responses.
func findUIDValidity(responses []response) (string, bool) {
	for _, response := range responses {
		if match := uidValidityPattern.FindStringSubmatch(response.text); match != nil {
			return match[1], true
		}
	}
	return "", false
}

// parseSearch collects numeric UIDs from all untagged SEARCH responses.
func parseSearch(responses []response) []string {
	uids := []string{}
	for _, response := range responses {
		fields := strings.Fields(response.text)
		if len(fields) < 2 || fields[0] != "*" || !strings.EqualFold(fields[1], "SEARCH") {
			continue
		}
		for _, field := range fields[2:] {
			if isDigits(field) {
				uids = append(uids, field)
			}
		}
	}
	return uids
}

// isDigits reports whether value is a non-empty decimal number, which is the
// only form accepted for IMAP UIDs.
func isDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

// gmailIDBatch bounds one UID FETCH command. Gmail accepts long UID sets, but
// a smaller batch keeps one command well inside a single response budget.
const gmailIDBatch = 200

var (
	literalPattern     = regexp.MustCompile(`\{(\d+)\+?\}$`)
	uidValidityPattern = regexp.MustCompile(`(?i)\[UIDVALIDITY\s+(\d+)\]`)
	gmailIDPattern     = regexp.MustCompile(`(?i)\bX-GM-MSGID\s+(\d+)`)
	fetchUIDPattern    = regexp.MustCompile(`(?i)\bUID\s+(\d+)`)
)
