package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/vyro/backend/internal/models"
)

// Regression tests for the 13 defects found in the 0.7.13 needle-tip
// bug hunt (2026-11-24) and fixed on this branch. Each test replays
// the bug hunt's repro and asserts the FIXED behaviour.

// #1: a chat shows the NEWEST 50 messages on open; offset pages
// further back in time (offset counts from the newest message).
func TestBughuntNewestMessagesFirst(t *testing.T) {
	h := newTestHandler()
	aliceTok, _ := register(t, h, "alice@example.com", "alice")
	bobTok, bobID := register(t, h, "bob@example.com", "bob")
	dm := makeDM(t, h, aliceTok, bobID)

	for i := 0; i < 60; i++ {
		sendMsg(t, h, aliceTok, dm, map[string]interface{}{
			"content": "bulk-" + itoa(i),
		})
	}
	list := func(tok, path string) []models.Message {
		t.Helper()
		rec := doJSON(t, h, http.MethodGet, path, nil, tok)
		if rec.Code != http.StatusOK {
			t.Fatalf("list %s: %d %s", path, rec.Code, rec.Body.String())
		}
		var msgs []models.Message
		mustDecode(t, rec, &msgs)
		return msgs
	}
	// First page: the newest 50 (bulk-10..bulk-59), chronological.
	page1 := list(aliceTok, "/api/chats/"+dm+"/messages")
	if len(page1) != 50 {
		t.Fatalf("page 1: got %d messages, want 50", len(page1))
	}
	if page1[0].Content != "bulk-10" || page1[49].Content != "bulk-59" {
		t.Fatalf("page 1: got %q..%q, want bulk-10..bulk-59",
			page1[0].Content, page1[49].Content)
	}
	// Second page: the oldest 10 (bulk-0..bulk-9).
	page2 := list(aliceTok, "/api/chats/"+dm+"/messages?limit=50&offset=50")
	if len(page2) != 10 {
		t.Fatalf("page 2: got %d messages, want 10", len(page2))
	}
	if page2[0].Content != "bulk-0" || page2[9].Content != "bulk-9" {
		t.Fatalf("page 2: got %q..%q, want bulk-0..bulk-9",
			page2[0].Content, page2[9].Content)
	}
	// Bob listing the chat marks the newest messages delivered, so
	// Alice's newest message reaches "delivered" (read receipts lagged
	// before the fix because only the oldest 50 were ever loaded).
	_ = list(bobTok, "/api/chats/"+dm+"/messages")
	again := list(aliceTok, "/api/chats/"+dm+"/messages")
	if again[49].Status != "delivered" {
		t.Fatalf("newest message status = %q, want delivered", again[49].Status)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	digits := []byte{}
	for i > 0 {
		digits = append([]byte{byte('0' + i%10)}, digits...)
		i /= 10
	}
	return string(digits)
}

// #2: login rate limiting must not depend on the client connection:
// 6 wrong passwords hit 429 whether each attempt opens a fresh
// connection (new ephemeral port) or reuses one, and whether the
// client IP arrives via X-Forwarded-For (Render proxy) or directly.
func TestBughuntLoginRateLimitByIP(t *testing.T) {
	login := func(h *Handler, remoteAddr, xff string) int {
		body, _ := json.Marshal(map[string]string{
			"email": "alice@example.com", "password": "wrong-password",
		})
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
		req.RemoteAddr = remoteAddr
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		rec := httptest.NewRecorder()
		h.Login(rec, req)
		return rec.Code
	}

	// Fresh connection (new ephemeral port) per attempt.
	h := newTestHandler()
	register(t, h, "alice@example.com", "alice")
	for i := 0; i < 5; i++ {
		if code := login(h, "192.0.2.1:1000"+itoa(i), ""); code != http.StatusUnauthorized {
			t.Fatalf("fresh-conn attempt %d: got %d, want 401", i+1, code)
		}
	}
	if code := login(h, "192.0.2.1:10005", ""); code != http.StatusTooManyRequests {
		t.Fatalf("fresh-conn attempt 6: got %d, want 429", code)
	}

	// One persistent connection (same RemoteAddr).
	h = newTestHandler()
	register(t, h, "alice@example.com", "alice")
	for i := 0; i < 5; i++ {
		if code := login(h, "192.0.2.1:1234", ""); code != http.StatusUnauthorized {
			t.Fatalf("same-conn attempt %d: got %d, want 401", i+1, code)
		}
	}
	if code := login(h, "192.0.2.1:1234", ""); code != http.StatusTooManyRequests {
		t.Fatalf("same-conn attempt 6: got %d, want 429", code)
	}

	// Behind the Render proxy: X-Forwarded-For carries the real IP
	// (last entry — a spoofed prefix must not open a new bucket).
	h = newTestHandler()
	register(t, h, "alice@example.com", "alice")
	for i := 0; i < 5; i++ {
		if code := login(h, "10.0.0.1:5000", "1.2.3.4, 203.0.113.7"); code != http.StatusUnauthorized {
			t.Fatalf("xff attempt %d: got %d, want 401", i+1, code)
		}
	}
	if code := login(h, "10.0.0.1:5001", "9.9.9.9, 203.0.113.7"); code != http.StatusTooManyRequests {
		t.Fatalf("xff attempt 6 (spoofed prefix, same real IP): got %d, want 429", code)
	}
	// A different real client IP gets its own bucket.
	if code := login(h, "10.0.0.1:5002", "203.0.113.8"); code != http.StatusUnauthorized {
		t.Fatalf("xff different IP: got %d, want 401", code)
	}
}

// #3: creating a DM with the same peer twice returns the existing
// thread (200, same id) instead of a second thread — in both
// directions. #12: a DM with yourself is rejected.
func TestBughuntDuplicateDMAndSelfDM(t *testing.T) {
	h := newTestHandler()
	aliceTok, aliceID := register(t, h, "alice@example.com", "alice")
	bobTok, bobID := register(t, h, "bob@example.com", "bob")

	createDM := func(tok, other string) (int, models.Chat) {
		t.Helper()
		rec := doJSON(t, h, http.MethodPost, "/api/chats", map[string]interface{}{
			"type": "dm", "member_ids": []string{other},
		}, tok)
		var chat models.Chat
		if rec.Code == http.StatusCreated || rec.Code == http.StatusOK {
			mustDecode(t, rec, &chat)
		}
		return rec.Code, chat
	}
	code1, first := createDM(aliceTok, bobID)
	if code1 != http.StatusCreated {
		t.Fatalf("first DM: got %d, want 201", code1)
	}
	code2, second := createDM(aliceTok, bobID)
	if code2 != http.StatusOK || second.ID != first.ID {
		t.Fatalf("second DM: got %d id %q, want 200 id %q", code2, second.ID, first.ID)
	}
	code3, third := createDM(bobTok, aliceID)
	if code3 != http.StatusOK || third.ID != first.ID {
		t.Fatalf("reverse DM: got %d id %q, want 200 id %q", code3, third.ID, first.ID)
	}
	rec := doJSON(t, h, http.MethodPost, "/api/chats", map[string]interface{}{
		"type": "dm", "member_ids": []string{aliceID},
	}, aliceTok)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("DM with self: got %d, want 400", rec.Code)
	}
	// Exactly one DM thread exists between them.
	rec = doJSON(t, h, http.MethodGet, "/api/chats", nil, aliceTok)
	var chats []models.Chat
	mustDecode(t, rec, &chats)
	dms := 0
	for _, c := range chats {
		if c.Type == "dm" {
			dms++
		}
	}
	if dms != 1 {
		t.Fatalf("DM threads between alice and bob: got %d, want 1", dms)
	}
}

// #4: a poll vote with singular option_index counts the vote;
// option_indexes keeps working.
func TestBughuntPollVoteSingularIndex(t *testing.T) {
	h := newTestHandler()
	aliceTok, aliceID := register(t, h, "alice@example.com", "alice")
	bobTok, bobID := register(t, h, "bob@example.com", "bob")
	group := makeGroup(t, h, aliceTok, []string{bobID})
	rec := doJSON(t, h, http.MethodPost, "/api/chats/"+group+"/polls", map[string]interface{}{
		"question": "Where?", "options": []string{"Park", "Cafe"},
	}, aliceTok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create poll: %d %s", rec.Code, rec.Body.String())
	}
	var poll models.Poll
	mustDecode(t, rec, &poll)
	rec = doJSON(t, h, http.MethodPost, "/api/polls/"+poll.ID+"/vote",
		map[string]interface{}{"option_index": 1}, bobTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("singular vote: %d %s", rec.Code, rec.Body.String())
	}
	var voted models.Poll
	mustDecode(t, rec, &voted)
	if len(voted.Votes) != 2 || voted.Votes[1] != 1 {
		t.Fatalf("singular vote counts = %v, want [0 1]", voted.Votes)
	}
	// option_indexes still works (re-vote to option 0).
	rec = doJSON(t, h, http.MethodPost, "/api/polls/"+poll.ID+"/vote",
		map[string]interface{}{"option_indexes": []int{0}}, bobTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("plural vote: %d %s", rec.Code, rec.Body.String())
	}
	mustDecode(t, rec, &voted)
	if len(voted.Votes) != 2 || voted.Votes[0] != 1 || voted.Votes[1] != 0 {
		t.Fatalf("plural vote counts = %v, want [1 0]", voted.Votes)
	}
	_ = aliceID
}

// #5: replying to a nonexistent message — or to a message from another
// chat — is rejected; a real reply (reply_to_id or the reply_to alias)
// is accepted.
func TestBughuntReplyValidation(t *testing.T) {
	h := newTestHandler()
	aliceTok, _ := register(t, h, "alice@example.com", "alice")
	bobTok, bobID := register(t, h, "bob@example.com", "bob")
	_, carolID := register(t, h, "carol@example.com", "carol")
	dm := makeDM(t, h, aliceTok, bobID)
	otherDM := makeDM(t, h, aliceTok, carolID)

	send := func(tok, chatID string, body map[string]interface{}) int {
		t.Helper()
		rec := doJSON(t, h, http.MethodPost, "/api/chats/"+chatID+"/messages", body, tok)
		return rec.Code
	}
	if code := send(aliceTok, dm, map[string]interface{}{
		"content": "ghost reply", "reply_to": "nonexistent-msg-id",
	}); code != http.StatusBadRequest {
		t.Fatalf("reply_to ghost: got %d, want 400", code)
	}
	if code := send(aliceTok, dm, map[string]interface{}{
		"content": "ghost reply", "reply_to_id": "nonexistent-msg-id",
	}); code != http.StatusBadRequest {
		t.Fatalf("reply_to_id ghost: got %d, want 400", code)
	}
	foreign := sendMsg(t, h, aliceTok, otherDM, map[string]interface{}{"content": "other chat"})
	if code := send(aliceTok, dm, map[string]interface{}{
		"content": "cross-chat reply", "reply_to_id": foreign.ID,
	}); code != http.StatusBadRequest {
		t.Fatalf("reply to message from another chat: got %d, want 400", code)
	}
	real := sendMsg(t, h, aliceTok, dm, map[string]interface{}{"content": "hello"})
	if code := send(bobTok, dm, map[string]interface{}{
		"content": "real reply", "reply_to_id": real.ID,
	}); code != http.StatusCreated {
		t.Fatalf("real reply (reply_to_id): got %d, want 201", code)
	}
	if code := send(bobTok, dm, map[string]interface{}{
		"content": "real reply alias", "reply_to": real.ID,
	}); code != http.StatusCreated {
		t.Fatalf("real reply (reply_to alias): got %d, want 201", code)
	}
}

// #6: no user's email is visible to other logged-in users — not in
// list responses, not searchable by email fragment. The requesting
// user's own email is still returned by /api/users/me.
func TestBughuntEmailNotExposed(t *testing.T) {
	h := newTestHandler()
	aliceTok, _ := register(t, h, "alice@example.com", "alice")
	register(t, h, "bob@example.com", "bob")

	list := func(tok, path string) (int, string) {
		t.Helper()
		rec := doJSON(t, h, http.MethodGet, path, nil, tok)
		return rec.Code, rec.Body.String()
	}
	code, body := list(aliceTok, "/api/users?search=bob")
	if code != http.StatusOK {
		t.Fatalf("list users: %d", code)
	}
	if strings.Contains(body, "bob@example.com") {
		t.Fatalf("list users leaks bob's email: %s", body)
	}
	if strings.Contains(body, `"email"`) {
		t.Fatalf("list users contains an email field: %s", body)
	}
	code, body = list(aliceTok, "/api/users?search=example.com")
	if code != http.StatusOK {
		t.Fatalf("email-fragment search: %d", code)
	}
	var users []models.PublicUser
	if err := json.Unmarshal([]byte(body), &users); err != nil {
		t.Fatalf("decode email-fragment search: %v", err)
	}
	if len(users) != 0 {
		t.Fatalf("search by email fragment returned %d users, want 0", len(users))
	}
	// /me still returns the requesting user's own email.
	code, body = list(aliceTok, "/api/users/me")
	if code != http.StatusOK || !strings.Contains(body, "alice@example.com") {
		t.Fatalf("/me: got %d body %s, want own email present", code, body)
	}
}

// #8: GET /api/chats honours limit/offset like GET /messages does.
func TestBughuntChatsPagination(t *testing.T) {
	h := newTestHandler()
	aliceTok, _ := register(t, h, "alice@example.com", "alice")
	_, bobID := register(t, h, "bob@example.com", "bob")
	_, carolID := register(t, h, "carol@example.com", "carol")
	_, daveID := register(t, h, "dave@example.com", "dave")
	makeDM(t, h, aliceTok, bobID)
	makeDM(t, h, aliceTok, carolID)
	makeDM(t, h, aliceTok, daveID)

	count := func(path string) int {
		t.Helper()
		rec := doJSON(t, h, http.MethodGet, path, nil, aliceTok)
		if rec.Code != http.StatusOK {
			t.Fatalf("list %s: %d %s", path, rec.Code, rec.Body.String())
		}
		var chats []models.Chat
		mustDecode(t, rec, &chats)
		return len(chats)
	}
	if n := count("/api/chats"); n != 3 {
		t.Fatalf("no pagination: got %d chats, want 3", n)
	}
	if n := count("/api/chats?limit=2"); n != 2 {
		t.Fatalf("limit=2: got %d chats, want 2", n)
	}
	if n := count("/api/chats?limit=2&offset=2"); n != 1 {
		t.Fatalf("limit=2&offset=2: got %d chats, want 1", n)
	}
	if n := count("/api/chats?offset=3"); n != 0 {
		t.Fatalf("offset=3: got %d chats, want 0", n)
	}
}

// #9: "@" search strips ALL leading/trailing "@"; a query of only
// "@" matches nobody.
func TestBughuntAtSearchVariants(t *testing.T) {
	h := newTestHandler()
	aliceTok, _ := register(t, h, "alice@example.com", "alice")
	register(t, h, "bob@example.com", "bob")

	search := func(q string) []models.PublicUser {
		t.Helper()
		rec := doJSON(t, h, http.MethodGet, "/api/users?search="+url.QueryEscape(q), nil, aliceTok)
		if rec.Code != http.StatusOK {
			t.Fatalf("search %q: %d %s", q, rec.Code, rec.Body.String())
		}
		var users []models.PublicUser
		mustDecode(t, rec, &users)
		return users
	}
	for _, q := range []string{"@bob", "@@bob", "bob@", "@@bob@@", " @bob "} {
		if got := search(q); len(got) != 1 {
			t.Fatalf("search %q: got %d users, want 1 (bob)", q, len(got))
		}
	}
	if got := search("@"); len(got) != 0 {
		t.Fatalf("search @: got %d users, want 0", len(got))
	}
	if got := search("@@"); len(got) != 0 {
		t.Fatalf("search @@: got %d users, want 0", len(got))
	}
}

// #10: messages are capped at 4096 characters (runes, not bytes).
func TestBughuntMessageLengthCap(t *testing.T) {
	h := newTestHandler()
	aliceTok, _ := register(t, h, "alice@example.com", "alice")
	_, bobID := register(t, h, "bob@example.com", "bob")
	dm := makeDM(t, h, aliceTok, bobID)

	send := func(body map[string]interface{}) int {
		t.Helper()
		rec := doJSON(t, h, http.MethodPost, "/api/chats/"+dm+"/messages", body, aliceTok)
		return rec.Code
	}
	if code := send(map[string]interface{}{"content": strings.Repeat("x", 4097)}); code != http.StatusBadRequest {
		t.Fatalf("4097 ASCII chars: got %d, want 400", code)
	}
	if code := send(map[string]interface{}{"content": strings.Repeat("x", 4096)}); code != http.StatusCreated {
		t.Fatalf("4096 ASCII chars: got %d, want 201", code)
	}
	// 3000 Persian chars are ~6000 bytes but only 3000 runes: allowed.
	if code := send(map[string]interface{}{"content": strings.Repeat("س", 3000)}); code != http.StatusCreated {
		t.Fatalf("3000 Persian chars: got %d, want 201", code)
	}
	if code := send(map[string]interface{}{"content": strings.Repeat("س", 4097)}); code != http.StatusBadRequest {
		t.Fatalf("4097 Persian chars: got %d, want 400", code)
	}
	// Media captions share the cap.
	if code := send(map[string]interface{}{
		"kind": "image", "file_url": "/uploads/fake.png", "file_size": 100,
		"content": strings.Repeat("y", 4097),
	}); code != http.StatusBadRequest {
		t.Fatalf("4097-char caption: got %d, want 400", code)
	}
}

// #11: only a single emoji is accepted as a reaction.
func TestBughuntReactionValidation(t *testing.T) {
	h := newTestHandler()
	aliceTok, _ := register(t, h, "alice@example.com", "alice")
	_, bobID := register(t, h, "bob@example.com", "bob")
	dm := makeDM(t, h, aliceTok, bobID)
	m := sendMsg(t, h, aliceTok, dm, map[string]interface{}{"content": "hi"})

	react := func(emoji string) int {
		t.Helper()
		rec := doJSON(t, h, http.MethodPost, "/api/messages/"+m.ID+"/reactions",
			map[string]interface{}{"emoji": emoji}, aliceTok)
		return rec.Code
	}
	if code := react("notanemoji"); code != http.StatusBadRequest {
		t.Fatalf("reaction notanemoji: got %d, want 400", code)
	}
	if code := react("hello world"); code != http.StatusBadRequest {
		t.Fatalf("reaction hello world: got %d, want 400", code)
	}
	for _, emoji := range []string{"👍", "❤️", "👨‍👩‍👧", "🇦🇫"} {
		if code := react(emoji); code != http.StatusOK {
			t.Fatalf("reaction %q: got %d, want 200", emoji, code)
		}
	}
}
