package reservation

import "testing"

func TestPriorityAndCompleteReservations(t *testing.T) {
	dataset, err := New(map[string]int64{"X": 4, "Y": 1}, []Request{
		{ID: "R10", Priority: 2, Items: map[string]int64{"X": 2}},
		{ID: "R2", Priority: 2, Items: map[string]int64{"X": 2}},
		{ID: "R3", Priority: 1, Items: map[string]int64{"X": 1, "Y": 2}},
		{ID: "R4", Priority: 1, Items: map[string]int64{"X": 2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct{ id, status string }{
		{"R3", Waiting}, {"R4", Reserved}, {"R2", Reserved}, {"R10", Waiting},
	} {
		entry := dataset.Requests[i]
		if entry.ID != want.id || entry.Status != want.status {
			t.Fatalf("entry %d: %+v", i, entry)
		}
	}
	shortages := dataset.Shortages(dataset.Requests[0])
	if shortages["X"] != 1 || shortages["Y"] != 1 || dataset.Free["Y"] != 1 {
		t.Fatalf("partial reservation or stale shortage: free=%v shortages=%v", dataset.Free, shortages)
	}
	if err := dataset.Cancel("R4"); err != nil {
		t.Fatal(err)
	}
	if dataset.Requests[1].Status != Cancelled || dataset.Requests[2].Status != Reserved ||
		dataset.Requests[3].Status != Reserved || dataset.Free["X"] != 0 {
		t.Fatalf("unexpected state after cancellation: %+v", dataset)
	}
}
