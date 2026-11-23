package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Two-phone delivery fix (2026-11-22): the app shows every username as
// "@username", so users type what they see — and "@bob" used to match
// nothing, on the server and in the app.
func TestListUsersSearchStripsAtPrefix(t *testing.T) {
	h := newTestHandler()
	aliceTok, _ := register(t, h, "alice@example.com", "alice")
	_, bobID := register(t, h, "bob@example.com", "bob")

	rec := doJSON(t, h, http.MethodGet, "/api/users?search=@bob", nil, aliceTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("search @bob: expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	var users []struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&users); err != nil {
		t.Fatalf("decode users: %v", err)
	}
	for _, u := range users {
		if u.ID == bobID {
			return
		}
	}
	t.Fatalf("search @bob: bob not in results: %+v", users)
}

// Two-phone delivery fix: creating a chat must tell every member live,
// including a member whose socket predates the chat (and so joined no
// room for it) — otherwise the new DM stays invisible on their phone
// until they restart the app.
func TestCreateChatEmitsChatCreated(t *testing.T) {
	h := newTestHandler()
	aliceTok, _ := register(t, h, "alice@example.com", "alice")
	_, bobID := register(t, h, "bob@example.com", "bob")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.Hub.Serve(w, r, bobID, nil, nil, nil)
	}))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer conn.Close()
	time.Sleep(100 * time.Millisecond) // let the hub register the connection

	rec := doJSON(t, h, http.MethodPost, "/api/chats", map[string]interface{}{
		"type": "dm", "member_ids": []string{bobID},
	}, aliceTok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create DM: expected 201, got %d %s", rec.Code, rec.Body.String())
	}
	var chat struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&chat); err != nil || chat.ID == "" {
		t.Fatalf("decode created chat: %v (%s)", err, rec.Body.String())
	}

	// Bob must receive chat_created live (his own presence event may
	// come first — read until the deadline and look for it).
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("bob received no chat_created: %v", err)
		}
		var ev struct {
			Type   string `json:"type"`
			ChatID string `json:"chat_id"`
		}
		if err := json.Unmarshal(raw, &ev); err != nil {
			t.Fatalf("decode event %s: %v", raw, err)
		}
		if ev.Type == "chat_created" && ev.ChatID == chat.ID {
			return
		}
	}
}
