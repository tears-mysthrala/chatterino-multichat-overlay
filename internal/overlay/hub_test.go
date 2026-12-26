package overlay

import (
	"reflect"
	"strconv"
	"testing"
)

func TestHubReplayWindow(t *testing.T) {
	for _, limit := range []int{0, 1, 3, 100, 500} {
		t.Run(strconv.Itoa(limit), func(t *testing.T) {
			h := NewHub(limit)
			stream, _, stop := h.Subscribe("panel")
			defer stop()
			var want []Message
			for i := 0; i < 3*limit+30; i++ {
				m := Message{Panel: "panel", Platform: "one", Kind: "text_message", ID: strconv.Itoa(i % (limit + 2)), Text: strconv.Itoa(i), Timestamp: 1}
				if i%7 == 0 {
					m.ID = ""
				}
				if i%5 == 0 {
					m.Platform = "two"
				}
				if i%4 == 0 && len(want) > 0 {
					m.ID, m.Platform = want[0].ID, want[0].Platform
				}
				duplicate := false
				for _, old := range want {
					if m.ID != "" && old.Platform == m.Platform && old.ID == m.ID {
						duplicate = true
						break
					}
				}
				h.Publish(m)
				select {
				case got := <-stream:
					if duplicate || !reflect.DeepEqual(got, m) {
						t.Fatalf("unexpected delivery at %d: %+v", i, got)
					}
				default:
					if !duplicate {
						t.Fatalf("missing delivery at %d", i)
					}
				}
				if !duplicate {
					want = append(want, m)
					if len(want) > limit {
						want = want[1:]
					}
				}
				if i%29 == 0 {
					_, replay, cancel := h.Subscribe("panel")
					cancel()
					if !reflect.DeepEqual(replay, append([]Message(nil), want...)) {
						t.Fatalf("replay order at %d", i)
					}
					if len(replay) > 0 {
						replay[0].Text = "changed"
						if !reflect.DeepEqual(h.Snapshot()["panel"][0], want[0]) {
							t.Fatal("subscription aliases history")
						}
					}
				}
			}
			snapshot := h.Snapshot()
			if !reflect.DeepEqual(snapshot["panel"], append([]Message(nil), want...)) {
				t.Fatal("wrong snapshot")
			}
			if p, s, n := h.Stats(); p != 1 || s != 1 || n != limit {
				t.Fatalf("stats %d/%d/%d", p, s, n)
			}
			if limit > 0 {
				restored := NewHub(limit)
				restored.Restore(snapshot)
				for _, old := range want {
					if old.ID != "" {
						restored.Publish(old)
					}
				}
				if !reflect.DeepEqual(restored.Snapshot(), snapshot) {
					t.Fatal("restore lost deduplication")
				}
				snapshot["panel"][0].Text = "changed"
				if h.Snapshot()["panel"][0].Text == "changed" {
					t.Fatal("snapshot aliases history")
				}
			}
		})
	}
}

func TestHubIdentityAndEviction(t *testing.T) {
	h := NewHub(2)
	a := Message{Panel: "a", Platform: "x", ID: "1"}
	b, c := a, a
	b.Platform = "y"
	c.Panel = "b"
	for _, m := range []Message{a, b, c, a} {
		h.Publish(m)
	}
	if !reflect.DeepEqual(h.Snapshot()["a"], []Message{a, b}) {
		t.Fatal("platform or duplicate changed the replay window")
	}
	h.Publish(Message{Panel: "a"})
	h.Publish(a)
	got := h.Snapshot()
	if !reflect.DeepEqual(got["a"], []Message{{Panel: "a"}, a}) || !reflect.DeepEqual(got["b"], []Message{c}) {
		t.Fatalf("eviction or identity mismatch: %+v", got)
	}
}

func BenchmarkHubPublish(b *testing.B) {
	for _, size := range []int{1, 100, 500} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			h := NewHub(size)
			messages := make([]Message, size+1)
			for i := range messages {
				messages[i] = Message{Panel: "p", Platform: "twitch", ID: strconv.Itoa(i), Kind: "text_message", Text: "hello"}
			}
			for _, m := range messages[:size] {
				h.Publish(m)
			}
			b.ReportAllocs()
			i := size
			for b.Loop() {
				h.Publish(messages[i])
				i = (i + 1) % len(messages)
			}
		})
	}
}
