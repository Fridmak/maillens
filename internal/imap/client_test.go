package imap

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/domain"
	"github.com/Fridmak/maillens/internal/gmail"
)

// fakeServer drives the server side of a net.Pipe connection.
type fakeServer struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
	w    *bufio.Writer
}

// newFakeClient returns a client whose transport is an in-memory pipe.
func newFakeClient(t *testing.T) (*Client, *fakeServer) {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	server := &fakeServer{
		t:    t,
		conn: serverConn,
		r:    bufio.NewReader(serverConn),
		w:    bufio.NewWriter(serverConn),
	}
	client := newClient(clientConn, 2*time.Second)
	t.Cleanup(func() {
		_ = clientConn.Close()
		_ = serverConn.Close()
	})
	return client, server
}

// runScript executes the server script in a goroutine and makes sure it is
// finished before the test ends.
func runScript(t *testing.T, server *fakeServer, script func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		script()
	}()
	t.Cleanup(func() {
		_ = server.conn.Close()
		<-done
	})
}

// expectCommand reads one command line and compares it with want.
func (s *fakeServer) expectCommand(want string) bool {
	s.t.Helper()
	line, err := s.r.ReadString('\n')
	if err != nil {
		s.t.Errorf("read command: %v", err)
		return false
	}
	got := strings.TrimRight(line, "\r\n")
	if got != want {
		s.t.Errorf("command = %q, want %q", got, want)
	}
	return true
}

// write sends raw response bytes to the client.
func (s *fakeServer) write(text string) {
	s.t.Helper()
	if _, err := io.WriteString(s.w, text); err != nil {
		s.t.Errorf("write response: %v", err)
		return
	}
	if err := s.w.Flush(); err != nil {
		s.t.Errorf("flush response: %v", err)
	}
}

// writeFetch sends one untagged FETCH response with a literal payload.
func (s *fakeServer) writeFetch(sequence int, uid, descriptor string, payload []byte, tag string) {
	s.t.Helper()
	s.write(fmt.Sprintf("* %d FETCH (UID %s %s {%d}\r\n", sequence, uid, descriptor, len(payload)))
	s.write(string(payload))
	s.write(")\r\n" + tag + " OK FETCH completed\r\n")
}

// fetchScript answers a header fetch and a body fetch.
func fetchScript(server *fakeServer, uid string, headers, body []byte) {
	server.expectCommand(fmt.Sprintf("a1 UID FETCH %s (X-GM-MSGID BODY.PEEK[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)])", uid))
	server.writeFetch(1, uid, "BODY[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)]", headers, "a1")
	server.expectCommand(fmt.Sprintf("a2 UID FETCH %s (BODY.PEEK[]<0.131072>)", uid))
	server.writeFetch(1, uid, "BODY[]<0>", body, "a2")
}

func TestGreeting(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		client, server := newFakeClient(t)
		runScript(t, server, func() {
			server.write("* OK Gmail ready\r\n")
		})
		preauth, err := client.greet(context.Background())
		if err != nil {
			t.Fatalf("greet: %v", err)
		}
		if preauth {
			t.Fatal("preauth = true, want false")
		}
	})

	t.Run("preauth", func(t *testing.T) {
		client, server := newFakeClient(t)
		runScript(t, server, func() {
			server.write("* PREAUTH already authenticated\r\n")
		})
		preauth, err := client.greet(context.Background())
		if err != nil {
			t.Fatalf("greet: %v", err)
		}
		if !preauth {
			t.Fatal("preauth = false, want true")
		}
	})

	t.Run("bye", func(t *testing.T) {
		client, server := newFakeClient(t)
		runScript(t, server, func() {
			server.write("* BYE too many connections\r\n")
		})
		if _, err := client.greet(context.Background()); err == nil || !strings.Contains(err.Error(), "too many connections") {
			t.Fatalf("err = %v, want BYE detail", err)
		}
	})

	t.Run("garbage", func(t *testing.T) {
		client, server := newFakeClient(t)
		runScript(t, server, func() {
			server.write("hello\r\n")
		})
		if _, err := client.greet(context.Background()); err == nil || !strings.Contains(err.Error(), "unexpected response") {
			t.Fatalf("err = %v, want unexpected response", err)
		}
	})
}

func TestLoginQuotesCredentials(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand(`a1 LOGIN "user\"quote@example.com" "pa\\ss"`)
		server.write("* OK logged in\r\na1 OK LOGIN completed\r\n")
	})
	if err := client.login(context.Background(), `user"quote@example.com`, `pa\ss`); err != nil {
		t.Fatalf("login: %v", err)
	}
}

func TestLoginRejected(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand(`a1 LOGIN "user@example.com" "wrong"`)
		server.write("a1 NO [AUTHENTICATIONFAILED] Invalid credentials\r\n")
	})
	err := client.login(context.Background(), "user@example.com", "wrong")
	if err == nil {
		t.Fatal("login succeeded, want error")
	}
	if !strings.HasPrefix(err.Error(), "imap: login:") {
		t.Fatalf("err = %v, want imap: login prefix", err)
	}
	for _, part := range []string{"NO", "AUTHENTICATIONFAILED", "Invalid credentials"} {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("err = %v, want %q", err, part)
		}
	}
}

func TestLoginRejectsForbiddenCharacters(t *testing.T) {
	client, _ := newFakeClient(t)
	err := client.login(context.Background(), "user\r\n@example.com", "password")
	if err == nil || !strings.Contains(err.Error(), "forbidden") {
		t.Fatalf("err = %v, want forbidden characters", err)
	}
	err = client.login(context.Background(), "user@example.com", "pass\x00word")
	if err == nil || !strings.Contains(err.Error(), "forbidden") {
		t.Fatalf("err = %v, want forbidden characters", err)
	}
}

func TestSelectINBOX(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand("a1 SELECT INBOX")
		server.write("* FLAGS (\\Answered \\Flagged)\r\n")
		server.write("* 12 EXISTS\r\n")
		server.write("* OK [UIDVALIDITY 987654321] UIDs valid\r\n")
		server.write("a1 OK [READ-WRITE] SELECT completed\r\n")
	})
	uidValidity, err := client.SelectINBOX(context.Background())
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if uidValidity != "987654321" {
		t.Fatalf("uidvalidity = %q, want 987654321", uidValidity)
	}
}

func TestSelectINBOXWithoutUIDValidity(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand("a1 SELECT INBOX")
		server.write("* 1 EXISTS\r\na1 OK SELECT completed\r\n")
	})
	if _, err := client.SelectINBOX(context.Background()); err == nil || !strings.Contains(err.Error(), "no UIDVALIDITY") {
		t.Fatalf("err = %v, want no UIDVALIDITY", err)
	}
}

func TestSelectINBOXServerError(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand("a1 SELECT INBOX")
		server.write("a1 NO [CANNOT] mailbox locked\r\n")
	})
	_, err := client.SelectINBOX(context.Background())
	if err == nil || !strings.Contains(err.Error(), "imap: select inbox:") || !strings.Contains(err.Error(), "mailbox locked") {
		t.Fatalf("err = %v, want wrapped NO", err)
	}
}

func TestSearchUnseenSince(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand(`a1 UID SEARCH UNSEEN SINCE "05-Dec-2026"`)
		server.write("* SEARCH 3 7 9\r\n")
		server.write("a1 OK SEARCH completed\r\n")
	})
	uids, err := client.SearchUnseenSince(context.Background(), time.Date(2026, 12, 5, 20, 15, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if got, want := strings.Join(uids, ","), "3,7,9"; got != want {
		t.Fatalf("uids = %q, want %q", got, want)
	}
}

func TestSearchUnseenSinceEmptyAndMalformed(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand(`a1 UID SEARCH UNSEEN SINCE "01-Jan-2026"`)
		server.write("* SEARCH\r\n")
		server.write("* SEARCH 4 nope 15\r\n")
		server.write("* 3 EXISTS\r\n")
		server.write("a1 OK SEARCH completed\r\n")
	})
	uids, err := client.SearchUnseenSince(context.Background(), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if got, want := strings.Join(uids, ","), "4,15"; got != want {
		t.Fatalf("uids = %q, want %q", got, want)
	}
}

func TestSearchServerError(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand(`a1 UID SEARCH UNSEEN SINCE "05-Dec-2026"`)
		server.write("a1 BAD invalid search\r\n")
	})
	_, err := client.SearchUnseenSince(context.Background(), time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	if err == nil || !strings.Contains(err.Error(), "imap: search unseen since 05-Dec-2026:") || !strings.Contains(err.Error(), "invalid search") {
		t.Fatalf("err = %v, want wrapped BAD", err)
	}
}

func TestFetchDecodesHeadersAndQuotedPrintableBody(t *testing.T) {
	client, server := newFakeClient(t)
	headers := []byte("From: =?iso-8859-1?Q?Andr=E9?= <andre@example.com>\r\n" +
		"Subject: Weekly report\r\n" +
		"Date: Mon, 2 Jan 2006 15:04:05 -0700\r\n" +
		"Message-ID: <abc@example.com>\r\n\r\n")
	body := []byte("Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n\r\n" +
		"Hello=2C=20world=21\r\nSecond line")
	runScript(t, server, func() {
		fetchScript(server, "42", headers, body)
	})
	message, err := client.Fetch(context.Background(), "42")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if message.UID != "42" {
		t.Fatalf("uid = %q, want 42", message.UID)
	}
	if message.From != "André <andre@example.com>" {
		t.Fatalf("from = %q", message.From)
	}
	if message.Subject != "Weekly report" {
		t.Fatalf("subject = %q", message.Subject)
	}
	if message.MessageID != "abc@example.com" {
		t.Fatalf("message id = %q", message.MessageID)
	}
	if message.Date.Year() != 2006 || message.Date.Month() != time.January || message.Date.Day() != 2 {
		t.Fatalf("date = %v", message.Date)
	}
	if message.DateRaw != "Mon, 2 Jan 2006 15:04:05 -0700" {
		t.Fatalf("date raw = %q", message.DateRaw)
	}
	if message.Body != "Hello, world! Second line" {
		t.Fatalf("body = %q", message.Body)
	}
	wantLink := gmail.SearchLink(gmail.SearchQuery("abc@example.com", "", ""), "")
	if message.Link != wantLink {
		t.Fatalf("link = %q, want %q", message.Link, wantLink)
	}
}

func TestFetchDecodesRFC2047Subject(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte{0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2})
	client, server := newFakeClient(t)
	headers := []byte("From: sender@example.com\r\n" +
		"Subject: =?windows-1251?B?" + encoded + "?=\r\n" +
		"Date: not a date\r\n\r\n")
	body := []byte("Content-Type: text/plain; charset=utf-8\r\n\r\nplain")
	runScript(t, server, func() {
		fetchScript(server, "7", headers, body)
	})
	message, err := client.Fetch(context.Background(), "7")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if message.Subject != "Привет" {
		t.Fatalf("subject = %q, want %q", message.Subject, "Привет")
	}
	if !message.Date.IsZero() {
		t.Fatalf("date = %v, want zero", message.Date)
	}
	if message.DateRaw != "not a date" {
		t.Fatalf("date raw = %q", message.DateRaw)
	}
	if message.MessageID != "" {
		t.Fatalf("message id = %q, want empty", message.MessageID)
	}
	wantLink := gmail.SearchLink(gmail.SearchQuery("", "Привет", "sender@example.com"), "")
	if message.Link != wantLink {
		t.Fatalf("link = %q, want %q", message.Link, wantLink)
	}
}

func TestFetchHTMLOnly(t *testing.T) {
	client, server := newFakeClient(t)
	headers := []byte("Subject: HTML\r\n\r\n")
	body := []byte("Content-Type: text/html; charset=utf-8\r\n\r\n" +
		"<html><head><style>p { color: red }</style></head>" +
		"<body><!-- hidden --><p>Hello&nbsp;<b>world</b></p><script>alert('x')</script></body></html>")
	runScript(t, server, func() {
		fetchScript(server, "8", headers, body)
	})
	message, err := client.Fetch(context.Background(), "8")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if message.Body != "Hello world" {
		t.Fatalf("body = %q, want Hello world", message.Body)
	}
}

func TestFetchNestedMultipartPrefersPlainAndSkipsAttachment(t *testing.T) {
	client, server := newFakeClient(t)
	headers := []byte("Subject: Multipart\r\n\r\n")
	body := []byte("Content-Type: multipart/mixed; boundary=\"outer\"\r\n\r\n" +
		"--outer\r\n" +
		"Content-Type: multipart/alternative; boundary=\"inner\"\r\n\r\n" +
		"--inner\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" +
		"PGJhc2U2ND4=\r\n" +
		"--inner\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n\r\n" +
		"<p>HTML</p>\r\n" +
		"--inner--\r\n" +
		"--outer\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Disposition: attachment; filename=\"a.txt\"\r\n\r\n" +
		"attached\r\n" +
		"--outer--\r\n")
	runScript(t, server, func() {
		fetchScript(server, "9", headers, body)
	})
	message, err := client.Fetch(context.Background(), "9")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if message.Body != "<base64>" {
		t.Fatalf("body = %q, want <base64>", message.Body)
	}
}

func TestFetchCharsets(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "windows-1251",
			body: "Content-Type: text/plain; charset=windows-1251\r\n\r\n" + string([]byte{0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2}),
			want: "Привет",
		},
		{
			name: "iso-8859-1",
			body: "Content-Type: text/plain; charset=iso-8859-1\r\n\r\nCaf\xe9",
			want: "Café",
		},
		{
			name: "unknown",
			body: "Content-Type: text/plain; charset=x-unknown\r\n\r\n" + string([]byte{0xFF}) + "a",
			want: "\uFFFDa",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client, server := newFakeClient(t)
			headers := []byte("Subject: charset\r\n\r\n")
			runScript(t, server, func() {
				fetchScript(server, "10", headers, []byte(test.body))
			})
			message, err := client.Fetch(context.Background(), "10")
			if err != nil {
				t.Fatalf("fetch: %v", err)
			}
			if message.Body != test.want {
				t.Fatalf("body = %q, want %q", message.Body, test.want)
			}
		})
	}
}

func TestFetchMissingSubject(t *testing.T) {
	client, server := newFakeClient(t)
	headers := []byte("From: sender@example.com\r\nDate: Tue, 03 Jan 2006 15:04:05 -0700\r\n\r\n")
	body := []byte("Subject: inside\r\n\r\nbody")
	runScript(t, server, func() {
		fetchScript(server, "9", headers, body)
	})
	message, err := client.Fetch(context.Background(), "9")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if message.Subject != domain.NoSubject {
		t.Fatalf("subject = %q, want %q", message.Subject, domain.NoSubject)
	}
	wantLink := gmail.SearchLink("from:(example.com)", "")
	if message.Link != wantLink {
		t.Fatalf("link = %q, want %q", message.Link, wantLink)
	}
}

func TestFetchInvalidUID(t *testing.T) {
	client, _ := newFakeClient(t)
	for _, uid := range []string{"", "1 2", "abc", "-1"} {
		if _, err := client.Fetch(context.Background(), uid); err == nil || !strings.Contains(err.Error(), "invalid uid") {
			t.Fatalf("uid %q: err = %v, want invalid uid", uid, err)
		}
	}
}

func TestFetchFallsBackWithoutGmailExtension(t *testing.T) {
	client, server := newFakeClient(t)
	headers := []byte("Subject: Fallback\r\nMessage-ID: <fallback@example.com>\r\n\r\n")
	body := []byte("Content-Type: text/plain\r\n\r\nhello")
	runScript(t, server, func() {
		server.expectCommand("a1 UID FETCH 15 (X-GM-MSGID BODY.PEEK[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)])")
		server.write("a1 NO unsupported fetch item\r\n")
		server.expectCommand("a2 UID FETCH 15 (BODY.PEEK[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)])")
		server.writeFetch(1, "15", "BODY[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)]", headers, "a2")
		server.expectCommand("a3 UID FETCH 15 (BODY.PEEK[]<0.131072>)")
		server.writeFetch(1, "15", "BODY[]<0>", body, "a3")
	})
	message, err := client.Fetch(context.Background(), "15")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	want := gmail.SearchLink(gmail.SearchQuery("fallback@example.com", "Fallback", ""), "")
	if message.Link != want {
		t.Fatalf("link = %q, want %q", message.Link, want)
	}
}

func TestFetchUsesGmailIDDirectLink(t *testing.T) {
	client, server := newFakeClient(t)
	headers := []byte("Subject: Direct\r\nMessage-ID: <direct@example.com>\r\n\r\n")
	body := []byte("Content-Type: text/plain\r\n\r\nhello")
	const gmailID = uint64(1278455344230334865)
	runScript(t, server, func() {
		server.expectCommand("a1 UID FETCH 16 (X-GM-MSGID BODY.PEEK[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)])")
		server.writeFetch(1, "16", "X-GM-MSGID 1278455344230334865 BODY[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)]", headers, "a1")
		server.expectCommand("a2 UID FETCH 16 (BODY.PEEK[]<0.131072>)")
		server.writeFetch(1, "16", "BODY[]<0>", body, "a2")
	})
	message, err := client.Fetch(context.Background(), "16")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if want := gmail.DirectLink(gmail.HexID(gmailID), ""); message.Link != want {
		t.Fatalf("link = %q, want %q", message.Link, want)
	}
	if want := gmail.HexID(gmailID); message.GmailID != want {
		t.Fatalf("gmail id = %q, want %q", message.GmailID, want)
	}
}

func TestGmailRefsBatch(t *testing.T) {
	client, server := newFakeClient(t)
	client.accountEmail = "user@example.com"
	runScript(t, server, func() {
		server.expectCommand("a1 UID FETCH 7,8 (X-GM-MSGID)")
		server.write("* 1 FETCH (UID 7 X-GM-MSGID 1278455344230334865)\r\n")
		server.write("* 2 FETCH (UID 8 X-GM-MSGID 42)\r\n")
		server.write("a1 OK FETCH completed\r\n")
	})
	refs, err := client.GmailRefs(context.Background(), []string{"7", "8", "7"})
	if err != nil {
		t.Fatalf("gmail refs: %v", err)
	}
	if len(refs) != 2 {
		t.Fatalf("refs=%v, want one entry per unique UID", refs)
	}
	if want := gmail.DirectLink("11bdfc5cae0c8191", "user@example.com"); refs["7"].Link != want || refs["7"].ID != "11bdfc5cae0c8191" {
		t.Fatalf("ref 7=%+v, want %q", refs["7"], want)
	}
	if refs["8"].ID != "2a" {
		t.Fatalf("ref 8=%+v", refs["8"])
	}
}

func TestGmailRefsRejectsInvalidUID(t *testing.T) {
	client, _ := newFakeClient(t)
	if _, err := client.GmailRefs(context.Background(), []string{"7", "bad"}); err == nil || !strings.Contains(err.Error(), "invalid uid") {
		t.Fatalf("err=%v, want invalid uid", err)
	}
}

func TestFetchHeaderServerError(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand("a1 UID FETCH 12 (X-GM-MSGID BODY.PEEK[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)])")
		server.write("a1 NO headers unavailable\r\n")
		server.expectCommand("a2 UID FETCH 12 (BODY.PEEK[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)])")
		server.write("a2 NO headers unavailable\r\n")
	})
	_, err := client.Fetch(context.Background(), "12")
	if err == nil || !strings.Contains(err.Error(), "imap: fetch 12:") || !strings.Contains(err.Error(), "headers unavailable") {
		t.Fatalf("err = %v, want wrapped header NO", err)
	}
}

func TestFetchBodyServerError(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand("a1 UID FETCH 13 (X-GM-MSGID BODY.PEEK[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)])")
		server.writeFetch(1, "13", "BODY[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)]", []byte("Subject: x\r\n\r\n"), "a1")
		server.expectCommand("a2 UID FETCH 13 (BODY.PEEK[]<0.131072>)")
		server.write("a2 NO body unavailable\r\n")
	})
	_, err := client.Fetch(context.Background(), "13")
	if err == nil || !strings.Contains(err.Error(), "imap: fetch 13:") || !strings.Contains(err.Error(), "body unavailable") {
		t.Fatalf("err = %v, want wrapped body NO", err)
	}
}

func TestFetchMissingLiteral(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand("a1 UID FETCH 14 (X-GM-MSGID BODY.PEEK[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)])")
		server.write("* 1 FETCH (UID 14)\r\na1 OK FETCH completed\r\n")
	})
	_, err := client.Fetch(context.Background(), "14")
	if err == nil || !strings.Contains(err.Error(), "no FETCH literal") {
		t.Fatalf("err = %v, want no FETCH literal", err)
	}
}

func TestCommandRejectsBrokenResponses(t *testing.T) {
	tests := []struct {
		name     string
		response string
		want     string
	}{
		{name: "garbage", response: "garbage\r\n", want: "unexpected response"},
		{name: "empty", response: "\r\n", want: "empty response"},
		{name: "continuation", response: "+\r\n", want: "unexpected continuation"},
		{name: "unknown tagged status", response: "a1 FOO bar\r\n", want: "unexpected tagged status"},
		{name: "untagged bad", response: "* BAD broken\r\n", want: "server returned BAD"},
		{name: "oversized literal", response: "* 1 FETCH (BODY[] {2000000}\r\n", want: "exceeds limit"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client, server := newFakeClient(t)
			runScript(t, server, func() {
				server.expectCommand("a1 SELECT INBOX")
				server.write(test.response)
			})
			_, err := client.SelectINBOX(context.Background())
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("err = %v, want %q", err, test.want)
			}
		})
	}
}

func TestCommandTimeout(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand("a1 SELECT INBOX")
		// Keep the connection open without answering.
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := client.SelectINBOX(ctx)
	if err == nil {
		t.Fatal("select succeeded, want timeout")
	}
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("err = %v, want timeout", err)
	}
}

func TestCommandCanceledContext(t *testing.T) {
	client, _ := newFakeClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.SelectINBOX(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context canceled", err)
	}
}

func TestClose(t *testing.T) {
	client, server := newFakeClient(t)
	runScript(t, server, func() {
		server.expectCommand("a1 LOGOUT")
	})
	if err := client.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if _, err := client.SelectINBOX(context.Background()); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("err = %v, want closed", err)
	}
}

func TestQuoteArg(t *testing.T) {
	tests := []struct {
		value string
		want  string
	}{
		{value: "user@example.com", want: `"user@example.com"`},
		{value: `a"b`, want: `"a\"b"`},
		{value: `a\b`, want: `"a\\b"`},
	}
	for _, test := range tests {
		got, err := quoteArg(test.value)
		if err != nil {
			t.Fatalf("quoteArg(%q): %v", test.value, err)
		}
		if got != test.want {
			t.Fatalf("quoteArg(%q) = %q, want %q", test.value, got, test.want)
		}
	}
	if _, err := quoteArg("a\r\nb"); err == nil {
		t.Fatal("quoteArg accepted CRLF")
	}
	if _, err := quoteArg("a\x00b"); err == nil {
		t.Fatal("quoteArg accepted NUL")
	}
}

func TestLiteralSize(t *testing.T) {
	tests := []struct {
		line string
		size int
		ok   bool
	}{
		{line: "* 1 FETCH (BODY[] {123}", size: 123, ok: true},
		{line: "{0+}", size: 0, ok: true},
		{line: "plain line", ok: false},
		{line: "{}", ok: false},
	}
	for _, test := range tests {
		size, ok := literalSize(test.line)
		if size != test.size || ok != test.ok {
			t.Fatalf("literalSize(%q) = (%d, %v), want (%d, %v)", test.line, size, ok, test.size, test.ok)
		}
	}
}

func TestDialValidation(t *testing.T) {
	valid := Options{Host: "imap.example.com", Port: 993, Email: "user@example.com", Password: "secret"}
	tests := []struct {
		name string
		opts Options
	}{
		{name: "empty host", opts: Options{Email: valid.Email, Password: valid.Password}},
		{name: "low port", opts: Options{Host: valid.Host, Port: -1, Email: valid.Email, Password: valid.Password}},
		{name: "high port", opts: Options{Host: valid.Host, Port: 70000, Email: valid.Email, Password: valid.Password}},
		{name: "empty email", opts: Options{Host: valid.Host, Password: valid.Password}},
		{name: "empty password", opts: Options{Host: valid.Host, Email: valid.Email}},
		{name: "email newline", opts: Options{Host: valid.Host, Email: "a\n@example.com", Password: valid.Password}},
		{name: "password nul", opts: Options{Host: valid.Host, Email: valid.Email, Password: "a\x00b"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := Dial(context.Background(), test.opts); err == nil || !strings.Contains(err.Error(), "imap: dial") {
				t.Fatalf("err = %v, want dial validation error", err)
			}
		})
	}
}

func TestDialCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Dial(ctx, Options{Host: "127.0.0.1", Port: 993, Email: "user@example.com", Password: "secret"})
	if err == nil || !strings.Contains(err.Error(), "imap: dial") {
		t.Fatalf("err = %v, want dial error", err)
	}
}

func TestDialConnectionRefused(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	_, err = Dial(context.Background(), Options{
		Host:     "127.0.0.1",
		Port:     port,
		Email:    "user@example.com",
		Password: "secret",
		Timeout:  500 * time.Millisecond,
	})
	if err == nil || !strings.Contains(err.Error(), "imap: dial") {
		t.Fatalf("err = %v, want dial error", err)
	}
}

func TestDialTLSHandshakeFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		_, _ = conn.Write([]byte("this is not TLS\r\n"))
		_ = conn.Close()
	}()
	port := listener.Addr().(*net.TCPAddr).Port
	_, err = Dial(context.Background(), Options{
		Host:     "127.0.0.1",
		Port:     port,
		Email:    "user@example.com",
		Password: "secret",
		Timeout:  time.Second,
	})
	<-done
	if err == nil || !strings.Contains(err.Error(), "tls handshake") {
		t.Fatalf("err = %v, want tls handshake error", err)
	}
}
