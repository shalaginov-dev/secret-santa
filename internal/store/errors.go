package store

import "errors"

var (
	// ErrNotFound — запись не найдена (игра, участник, назначение).
	ErrNotFound = errors.New("store: not found")
	// ErrActiveGameExists — уже есть активная игра (open или drawn), вторую создать нельзя.
	ErrActiveGameExists = errors.New("store: an active game already exists")
	// ErrGameNotOpen — игра уже не в статусе open: вступать, выходить и менять исключения поздно.
	ErrGameNotOpen = errors.New("store: game is not open for changes")
	// ErrBadStatus — действие недопустимо в текущем статусе игры.
	ErrBadStatus = errors.New("store: action is not allowed in the current game status")
	// ErrAlreadyJoined — пользователь уже участвует в игре.
	ErrAlreadyJoined = errors.New("store: user already joined the game")
	// ErrSelfPair — giver и receiver совпадают.
	ErrSelfPair = errors.New("store: giver and receiver must differ")
	// ErrNotEnoughParticipants — для жеребьёвки участников меньше MinParticipants.
	ErrNotEnoughParticipants = errors.New("store: not enough participants")
	// ErrDrawImpossible — с текущими исключениями корректной жеребьёвки не существует.
	ErrDrawImpossible = errors.New("store: no valid draw satisfies the exclusions")
)
