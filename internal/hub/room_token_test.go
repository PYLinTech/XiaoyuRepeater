package hub

import (
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestTokenRoomIdleSweepAndAgentDisconnectSafety(t *testing.T) {
	h, err := New(Config{
		MaxRoomsPerKey:         10,
		DefaultMaxParticipants: 4,
		MaxParticipantsCap:     20,
		RoomSweepInterval:      time.Hour,
		RoomOrphanTTL:          30 * time.Minute,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("new hub: %v", err)
	}
	defer h.Shutdown()

	info, hubErr := h.CreateRoom("k_test", "test-key", RoomOptions{
		Name:            "idle-test",
		MaxParticipants: 2,
		AuthMode:        AuthModeToken,
		IdleTTLSeconds:  15,
		JoinTokens: []JoinTokenOption{
			{Token: "token-alpha-0123456789", Subject: "alpha", MaxConnections: 1, ReplaceExisting: true},
		},
	})
	if hubErr != nil {
		t.Fatalf("create room: %v", hubErr)
	}

	// Agent disconnect does not mark token room offline or expire it under RoomOrphanTTL.
	h.DisconnectAgent("k_test", "agent_down")
	h.sweep(time.Now().Add(5 * time.Second))
	if _, ok := h.GetRoom(info.ID); !ok {
		t.Fatalf("token room reclaimed prematurely before idle TTL")
	}

	// While a participant is connected, room must not be reclaimed even past IdleTTL.
	h.mu.RLock()
	room := h.rooms[info.ID]
	h.mu.RUnlock()
	fakeParticipant := &Participant{
		ID:       "c_fake",
		Subject:  "alpha",
		tokenID:  "tk_1",
		JoinedAt: time.Now(),
	}
	if _, _, addErr := room.addParticipant(fakeParticipant); addErr != nil {
		t.Fatalf("add participant: %v", addErr)
	}
	h.sweep(time.Now().Add(time.Hour))
	if _, ok := h.GetRoom(info.ID); !ok {
		t.Fatalf("active token room must not be swept while participant present")
	}

	// Removing participant resets emptySince; room is swept once idle TTL elapses.
	if !room.removeParticipant(fakeParticipant.ID) {
		t.Fatalf("removeParticipant returned false")
	}
	h.sweep(time.Now().Add(5 * time.Second))
	if _, ok := h.GetRoom(info.ID); !ok {
		t.Fatalf("empty token room reclaimed before idle TTL elapsed")
	}
	h.sweep(time.Now().Add(20 * time.Second))
	if _, ok := h.GetRoom(info.ID); ok {
		t.Fatalf("empty token room should be reclaimed after idle TTL elapsed")
	}
}
