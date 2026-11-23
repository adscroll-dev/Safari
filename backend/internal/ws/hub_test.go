package ws

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/vyro/backend/internal/models"
)

// Two-phone delivery fix: a message must reach a member's connected
// devices even when the connection was opened before the chat existed
// (and so never joined its room). Rooms still scope typing and
// call-signaling relay, but they must not gate message delivery.
func TestBroadcastToChatReachesMembersNotInRoom(t *testing.T) {
	h := NewHub()
	noPresence := func(string) bool { return false }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := r.URL.Query().Get("user")
		chats := []string{}
		if user == "alice" {
			// Alice's connection joined room1 at connect time.
			chats = []string{"room1"}
		}
		// Bob's and Carol's connections joined no rooms: they were
		// opened before room1 existed.
		h.Serve(w, r, user, chats, nil, noPresence)
	}))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/"
	dial := func(user string) *websocket.Conn {
		c, _, err := websocket.DefaultDialer.Dial(wsURL+"?user="+user, nil)
		if err != nil {
			t.Fatalf("dial %s: %v", user, err)
		}
		return c
	}
	alice := dial("alice")
	defer alice.Close()
	bob := dial("bob")
	defer bob.Close()
	carol := dial("carol") // not a member of room1
	defer carol.Close()
	time.Sleep(100 * time.Millisecond) // let the hub register the connections

	msg := &models.Message{ChatID: "room1", Content: "hi"}
	delivered := h.BroadcastToChat("room1", []string{"alice", "bob"}, "alice",
		Event{Type: "message", ChatID: "room1", Message: msg})
	if len(delivered) != 1 || delivered[0] != "bob" {
		t.Fatalf("delivered = %v, want [bob]", delivered)
	}

	// Bob must receive the message even though he never joined room1.
	bob.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, raw, err := bob.ReadMessage()
	if err != nil {
		t.Fatalf("bob received nothing: %v", err)
	}
	var ev Event
	if err := json.Unmarshal(raw, &ev); err != nil || ev.Type != "message" {
		t.Fatalf("bob got unexpected event %s / %v", raw, err)
	}

	// The sender never receives their own message back.
	alice.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, _, err := alice.ReadMessage(); err == nil {
		t.Fatalf("alice (sender) received her own message")
	}
	// A non-member receives nothing.
	carol.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, _, err := carol.ReadMessage(); err == nil {
		t.Fatalf("carol (non-member) received an event")
	}
}
