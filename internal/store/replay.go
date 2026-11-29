package store

import (
	"context"
	"database/sql"
	"time"
)

type ReplayInfo struct {
	RoomID     string    `json:"room_id"`
	ScenarioID string    `json:"scenario_id"`
	Turn       int       `json:"turn"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	Players    []Player  `json:"players"`
}

func (s *Store) RecentReplays(ctx context.Context, limit int) ([]ReplayInfo, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,scenario_id,turn,created_at,updated_at FROM rooms WHERE EXISTS(SELECT 1 FROM players p WHERE p.room_id=rooms.id) ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	replays := []ReplayInfo{}
	for rows.Next() {
		var replay ReplayInfo
		var created, updated string
		if err := rows.Scan(&replay.RoomID, &replay.ScenarioID, &replay.Turn, &created, &updated); err != nil {
			return nil, err
		}
		replay.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		replay.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		replays = append(replays, replay)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for index := range replays {
		players, err := s.Players(ctx, replays[index].RoomID)
		if err != nil {
			return nil, err
		}
		replays[index].Players = players
	}
	return replays, nil
}

func (s *Store) ReplayLatestTurn(ctx context.Context, roomID string) (int, error) {
	var turn int
	err := s.DB.QueryRowContext(ctx, `SELECT turn FROM rooms WHERE id=?`, roomID).Scan(&turn)
	if err == sql.ErrNoRows {
		return 0, sql.ErrNoRows
	}
	return turn, err
}

func (s *Store) ReplayEvents(ctx context.Context, roomID string, turn int) ([]Event, error) {
	cutoff := "9999-12-31T23:59:59Z"
	var nextSnapshot string
	err := s.DB.QueryRowContext(ctx, `SELECT created_at FROM turns WHERE room_id=? AND turn=?`, roomID, turn+1).Scan(&nextSnapshot)
	if err == nil {
		cutoff = nextSnapshot
	} else if err != sql.ErrNoRows {
		return nil, err
	}
	return s.recentEvents(ctx, `SELECT id,turn,sequence,type,text,audience,created_at FROM events WHERE room_id=? AND (turn<? OR (turn=? AND created_at<?)) ORDER BY id DESC LIMIT 200`, roomID, turn, turn, cutoff)
}
