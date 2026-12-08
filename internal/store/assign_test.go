package store

import (
	"errors"
	"testing"
)

func seq(n int) []int64 {
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	return ids
}

// checkValid проверяет, что res — корректное распределение для ids.
func checkValid(t *testing.T, ids []int64, res []pair, excluded map[pair]struct{}) {
	t.Helper()
	if len(res) != len(ids) {
		t.Fatalf("got %d pairs, want %d", len(res), len(ids))
	}
	givers := map[int64]bool{}
	receivers := map[int64]bool{}
	for _, p := range res {
		if p.giver == p.receiver {
			t.Fatalf("self assignment: %v", p)
		}
		if _, bad := excluded[p]; bad {
			t.Fatalf("excluded pair used: %v", p)
		}
		if givers[p.giver] {
			t.Fatalf("giver %d appears twice", p.giver)
		}
		if receivers[p.receiver] {
			t.Fatalf("receiver %d appears twice", p.receiver)
		}
		givers[p.giver] = true
		receivers[p.receiver] = true
	}
	for _, id := range ids {
		if !givers[id] || !receivers[id] {
			t.Fatalf("participant %d is missing as giver or receiver", id)
		}
	}
}

func TestBuildAssignmentsBasic(t *testing.T) {
	for n := MinParticipants; n <= 15; n++ {
		for range 50 {
			ids := seq(n)
			res, err := buildAssignments(ids, nil, nil)
			if err != nil {
				t.Fatalf("n=%d: %v", n, err)
			}
			checkValid(t, ids, res, nil)
		}
	}
}

func TestBuildAssignmentsSingleCycleWithoutExclusions(t *testing.T) {
	ids := seq(8)
	for range 50 {
		res, err := buildAssignments(ids, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		next := map[int64]int64{}
		for _, p := range res {
			next[p.giver] = p.receiver
		}
		cur, steps := ids[0], 0
		for {
			cur = next[cur]
			steps++
			if cur == ids[0] {
				break
			}
		}
		if steps != len(ids) {
			t.Fatalf("cycle length %d, want %d (no mutual swaps expected)", steps, len(ids))
		}
	}
}

func TestBuildAssignmentsRespectsExclusions(t *testing.T) {
	ids := seq(6)
	excluded := map[pair]struct{}{
		{1, 2}: {}, {2, 1}: {}, // пара
		{3, 4}: {}, {4, 3}: {}, // пара
	}
	for range 100 {
		res, err := buildAssignments(ids, excluded, nil)
		if err != nil {
			t.Fatal(err)
		}
		checkValid(t, ids, res, excluded)
	}
}

func TestBuildAssignmentsFallsBackToPermutation(t *testing.T) {
	// Разрешены только 1<->2 и 3<->4: одного большого цикла нет, но перестановка есть.
	ids := seq(4)
	allowedPairs := map[pair]bool{{1, 2}: true, {2, 1}: true, {3, 4}: true, {4, 3}: true}
	excluded := map[pair]struct{}{}
	for _, g := range ids {
		for _, r := range ids {
			if g != r && !allowedPairs[pair{g, r}] {
				excluded[pair{g, r}] = struct{}{}
			}
		}
	}
	res, err := buildAssignments(ids, excluded, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkValid(t, ids, res, excluded)
}

func TestBuildAssignmentsImpossible(t *testing.T) {
	ids := seq(3)
	excluded := map[pair]struct{}{{1, 2}: {}, {1, 3}: {}} // 1 некому дарить
	_, err := buildAssignments(ids, excluded, nil)
	if !errors.Is(err, ErrDrawImpossible) {
		t.Fatalf("err = %v, want ErrDrawImpossible", err)
	}
}

func TestBuildAssignmentsAvoidsPreviousWhenPossible(t *testing.T) {
	ids := seq(5)
	previous := map[pair]struct{}{
		{1, 2}: {}, {2, 3}: {}, {3, 4}: {}, {4, 5}: {}, {5, 1}: {},
	}
	for range 100 {
		res, err := buildAssignments(ids, nil, previous)
		if err != nil {
			t.Fatal(err)
		}
		checkValid(t, ids, res, nil)
		for _, p := range res {
			if _, same := previous[p]; same {
				t.Fatalf("previous pair repeated: %v", p)
			}
		}
	}
}

func TestBuildAssignmentsRepeatsPreviousWhenOnlyOption(t *testing.T) {
	// При запрете 1->3 единственный вариант — 1->2->3->1, то есть ровно прошлая жеребьёвка.
	ids := seq(3)
	excluded := map[pair]struct{}{{1, 3}: {}}
	previous := map[pair]struct{}{{1, 2}: {}, {2, 3}: {}, {3, 1}: {}}
	res, err := buildAssignments(ids, excluded, previous)
	if err != nil {
		t.Fatal(err)
	}
	checkValid(t, ids, res, excluded)
}
