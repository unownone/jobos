package agentflow

import (
	"sync"
	"testing"
	"time"
)

func TestOneLoopPerLaneJoins(t *testing.T) {
	flow := New()
	first, joined := flow.StartOrJoin("sess-a", "acc", LaneFind, map[string]string{"max_shortlist_per_cycle": "3"})
	if joined || first.ID == "" || first.RunValues["max_shortlist_per_cycle"] != "3" {
		t.Fatalf("start %#v joined %v", first, joined)
	}
	second, joined := flow.StartOrJoin("sess-b", "acc", LaneFind, map[string]string{"max_shortlist_per_cycle": "9"})
	if !joined || second.ID != first.ID {
		t.Fatalf("join %#v %v", second, joined)
	}
	if second.RunValues["max_shortlist_per_cycle"] != "3" {
		t.Fatalf("join replaced the loop cap %#v", second.RunValues)
	}
	apply, joined := flow.StartOrJoin("sess-b", "acc", LaneApply, nil)
	if joined || apply.ID == first.ID || apply.Lane != LaneApply {
		t.Fatalf("apply loop %#v joined %v", apply, joined)
	}
}

func TestJoinDoesNotFillEmptyRunValues(t *testing.T) {
	flow := New()
	first, joined := flow.StartOrJoin("sess-a", "acc", LaneFind, nil)
	if joined || first.ID == "" || len(first.RunValues) != 0 {
		t.Fatalf("start %#v joined %v", first, joined)
	}
	second, joined := flow.StartOrJoin("sess-b", "acc", LaneFind, map[string]string{"max_shortlist_per_cycle": "9", "locations": "Berlin"})
	if !joined || second.ID != first.ID {
		t.Fatalf("join %#v %v", second, joined)
	}
	if len(second.RunValues) != 0 {
		t.Fatalf("joiner wrote run values onto a running loop %#v", second.RunValues)
	}
	created, joined := flow.StartOrJoin("sess-b", "acc", LaneApply, map[string]string{"max_applies_per_day": "2"})
	if joined || created.RunValues["max_applies_per_day"] != "2" {
		t.Fatalf("create should keep the brief %#v joined %v", created, joined)
	}
}

func TestDeployKeepsNewerLoop(t *testing.T) {
	flow := New()
	older := Loop{ID: "loop_old", Lane: LaneFind, AccountID: "acc", SessionID: "s1", Status: "running", CreatedAt: "2026-01-01T00:00:00Z"}
	newer := Loop{ID: "loop_new", Lane: LaneFind, AccountID: "acc", SessionID: "s2", Status: "running", CreatedAt: "2026-06-01T00:00:00Z"}
	flow.MergeAccountLoops("acc", []Loop{older, newer})
	var running, ended int
	for _, loop := range flow.AccountLoops("acc") {
		if loop.Status == "ended" {
			ended++
			if loop.ID != "loop_old" {
				t.Fatalf("ended %#v", loop)
			}
			continue
		}
		running++
		if loop.ID != "loop_new" {
			t.Fatalf("kept %#v", loop)
		}
	}
	if running != 1 || ended != 1 {
		t.Fatalf("running %d ended %d", running, ended)
	}
	joined, ok := flow.StartOrJoin("sess-c", "acc", LaneFind, nil)
	if !ok || joined.ID != "loop_new" {
		t.Fatalf("next client %#v ok %v", joined, ok)
	}
}

func TestStaleAdvanceIsNotApplied(t *testing.T) {
	flow := New()
	loop, _ := flow.StartOrJoin("sess", "acc", LaneFind, nil)
	started := make(chan struct{})
	release := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, applied, err := flow.CommitAdvance("acc", LaneFind, loop.ID, loop.AdvanceGen, func(current Loop) (Loop, error) {
			close(started)
			<-release
			current.Status = "done"
			current.Note = "first"
			return current, nil
		})
		if err != nil || !applied {
			t.Errorf("first applied %v err %v", applied, err)
		}
	}()
	<-started
	go func() {
		defer wg.Done()
		got, applied, err := flow.CommitAdvance("acc", LaneFind, loop.ID, loop.AdvanceGen, func(current Loop) (Loop, error) {
			current.Status = "blocked"
			current.Note = "stale"
			return current, nil
		})
		if err != nil || applied {
			t.Errorf("stale applied %v err %v", applied, err)
		}
		if got.Status != "done" || got.Note != "first" {
			t.Errorf("status after advance %#v", got)
		}
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
}
