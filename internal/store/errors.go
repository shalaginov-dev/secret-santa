package store

import "errors"

var (
	// ErrNotFound — запись не найдена (игра, участник, назначение).
	ErrNotFound = errors.New("store: not found")
	// ErrActiveGameExists — у админа уже есть активная игра (open или drawn).
	ErrActiveGameExists = errors.New("store: an active game already exists")
	// ErrInOtherGame — человек уже участвует в другой активной игре.
	ErrInOtherGame = errors.New("store: user is already in another active game")
	// ErrAlreadyAdmin — пользователь уже админ.
	ErrAlreadyAdmin = errors.New("store: user is already an admin")
	// ErrAdminHasGame — у админа есть игра, её удаление не подтверждено.
	ErrAdminHasGame = errors.New("store: admin has an active game")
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
