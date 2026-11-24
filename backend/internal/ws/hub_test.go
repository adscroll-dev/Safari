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

// Bug hunt #13: rejected client frames get an "error" event back
// instead of being silently ignored — subscribing to a chat the user
// is not a member of, an unknown frame type, and invalid JSON.
func TestSubscribeErrorsReturnErrorEvent(t *testing.T) {
	h := NewHub()
	h.CanJoin = func(userID, chatID string) bool { return chatID == "room1" }
	noPresence := func(string) bool { return false }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.Serve(w, r, "alice", []string{"room1"}, nil, noPresence)
	}))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(100 * time.Millisecond)

	readError := func(want string) {
		t.Helper()
		conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, raw, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("expected an error event, got read error: %v", err)
		}
		var ev Event
		if err := json.Unmarshal(raw, &ev); err != nil {
			t.Fatalf("error event is not valid JSON: %s", raw)
		}
		if ev.Type != "error" || ev.Error == "" {
			t.Fatalf("expected an error event, got %s", raw)
		}
		if want != "" && !strings.Contains(ev.Error, want) {
			t.Fatalf("error %q does not mention %q", ev.Error, want)
		}
	}

	// Subscribing to a chat the user is not a member of.
	if err := conn.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"subscribe","chat_id":"room-nope"}`)); err != nil {
		t.Fatalf("write subscribe: %v", err)
	}
	readError("cannot subscribe")
	// An unknown frame type.
	if err := conn.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"dance","chat_id":"room1"}`)); err != nil {
		t.Fatalf("write unknown frame: %v", err)
	}
	readError("unknown frame type")
	// Invalid JSON.
	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{not json`)); err != nil {
		t.Fatalf("write invalid JSON: %v", err)
	}
	readError("invalid frame")
	// Subscribing to a chat the user IS a member of is silent (no error).
	if err := conn.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"subscribe","chat_id":"room1"}`)); err != nil {
		t.Fatalf("write valid subscribe: %v", err)
	}
	conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, raw, err := conn.ReadMessage(); err == nil {
		t.Fatalf("valid subscribe produced an event: %s", raw)
	}
}
