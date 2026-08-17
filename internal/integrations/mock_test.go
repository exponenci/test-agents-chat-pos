package integrations

import "testing"

func TestMock_SideEffectsAreIdempotent(t *testing.T) {
	mock := NewMock()
	first, duplicate, err := mock.CreateEvent("Doctor", "2026-08-18T10:00:00+03:00", "2026-08-18T11:00:00+03:00", "Europe/Moscow", "same")
	if err != nil || duplicate {
		t.Fatalf("first=%+v duplicate=%v err=%v", first, duplicate, err)
	}
	second, duplicate, err := mock.CreateEvent("Different", "2026-08-19T10:00:00+03:00", "2026-08-19T11:00:00+03:00", "Europe/Moscow", "same")
	if err != nil || !duplicate || second.ID != first.ID || second.Title != first.Title {
		t.Fatalf("second=%+v duplicate=%v err=%v", second, duplicate, err)
	}
}
