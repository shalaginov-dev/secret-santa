package store

import (
	"math/rand/v2"
	"slices"
)

// pair — «giver дарит receiver».
type pair struct {
	giver, receiver int64
}

const (
	// Сколько случайных одиночных циклов пробуем, прежде чем искать произвольную перестановку.
	cycleAttempts = 500
	// Лимит шагов поиска перестановки с возвратами (защита от экспоненты).
	maxSearchSteps = 200_000
)

// buildAssignments подбирает для каждого участника ровно одного получателя:
// без самого себя, без пар из excluded, каждый получатель — ровно у одного дарителя.
//
// Пары из previous (прошлая жеребьёвка) по возможности не повторяются; если из-за
// исключений это невозможно, повтор допускается. Если корректного распределения
// нет вовсе — ErrDrawImpossible.
func buildAssignments(ids []int64, excluded, previous map[pair]struct{}) ([]pair, error) {
	allowed := func(g, r int64) bool {
		if g == r {
			return false
		}
		_, bad := excluded[pair{g, r}]
		return !bad
	}
	allowedFresh := func(g, r int64) bool {
		if !allowed(g, r) {
			return false
		}
		_, prev := previous[pair{g, r}]
		return !prev
	}

	if res, ok := search(ids, allowedFresh); ok {
		return res, nil
	}
	if len(previous) > 0 {
		if res, ok := search(ids, allowed); ok {
			return res, nil
		}
	}
	return nil, ErrDrawImpossible
}

// search сначала пробует собрать один большой цикл (никаких взаимных обменов A<->B),
// а если с учётом запретов цикла не нашлось — произвольную перестановку.
func search(ids []int64, allowed func(g, r int64) bool) ([]pair, bool) {
	n := len(ids)
	if n < 2 {
		return nil, false
	}

	order := slices.Clone(ids)
	for range cycleAttempts {
		rand.Shuffle(n, func(i, j int) { order[i], order[j] = order[j], order[i] })

		ok := true
		for i := range order {
			if !allowed(order[i], order[(i+1)%n]) {
				ok = false
				break
			}
		}
		if ok {
			res := make([]pair, n)
			for i := range order {
				res[i] = pair{order[i], order[(i+1)%n]}
			}
			return res, true
		}
	}
	return matchRandom(ids, allowed)
}

// matchRandom — случайная перестановка с возвратами: даритель за дарителем выбирает
// случайного допустимого свободного получателя.
func matchRandom(ids []int64, allowed func(g, r int64) bool) ([]pair, bool) {
	n := len(ids)
	givers := slices.Clone(ids)
	rand.Shuffle(n, func(i, j int) { givers[i], givers[j] = givers[j], givers[i] })

	used := make(map[int64]bool, n)
	res := make([]pair, 0, n)
	steps := 0

	var rec func(i int) bool
	rec = func(i int) bool {
		if i == n {
			return true
		}
		steps++
		if steps > maxSearchSteps {
			return false
		}

		g := givers[i]
		cands := make([]int64, 0, n)
		for _, r := range ids {
			if !used[r] && allowed(g, r) {
				cands = append(cands, r)
			}
		}
		rand.Shuffle(len(cands), func(a, b int) { cands[a], cands[b] = cands[b], cands[a] })

		for _, r := range cands {
			used[r] = true
			res = append(res, pair{g, r})
			if rec(i + 1) {
				return true
			}
			res = res[:len(res)-1]
			used[r] = false
		}
		return false
	}

	if rec(0) {
		return res, true
	}
	return nil, false
}
