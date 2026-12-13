package handlers

import "testing"

func TestRealtimeOverflowResyncAndCollectionIsolation(t *testing.T) {
	h := &realtimeHub{clients: map[chan string]string{}}
	client, _ := h.add("posts")
	other, _ := h.add("teams")
	for i := 0; i < 33; i++ {
		h.publish("posts:1")
	}
	select {
	case got := <-client:
		if got != "*" {
			t.Fatal("missing resync", got)
		}
	default:
		t.Fatal("overflow silently lost")
	}
	if len(other) != 0 {
		t.Fatal("cross-collection event")
	}
	h.remove(client)
	h.publish("*")
	if got := <-other; got != "*" {
		t.Fatal(got)
	}
}
