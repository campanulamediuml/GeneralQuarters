package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"

	"generalquarters/internal/game"
	"generalquarters/internal/store"
)

type strikeRollFileRecord struct {
	RoomToken  string    `json:"room_token"`
	RoomID     string    `json:"room_id"`
	Turn       int       `json:"turn"`
	RecordedAt time.Time `json:"recorded_at"`
	game.StrikeRollLog
}

func (s *Server) storeResolvedRoom(ctx context.Context, room store.Room, events []game.EngineEvent) (store.Room, error) {
	battleEvents := make([]game.EngineEvent, 0, len(events))
	for _, event := range events {
		if event.Type != "strike_roll_log" {
			battleEvents = append(battleEvents, event)
		}
	}
	resolved, err := s.store.Resolve(ctx, room, room.State, battleEvents)
	if err != nil {
		return resolved, err
	}
	s.writeStrikeRollLogs(room, events)
	return resolved, nil
}

func (s *Server) writeStrikeRollLogs(room store.Room, events []game.EngineEvent) {
	if s.logDir == "" || room.JoinToken == "" {
		return
	}
	token := game.NormalizeToken(room.JoinToken)
	if token == "" {
		return
	}
	recordedAt := time.Now().UTC()
	var output bytes.Buffer
	for _, event := range events {
		if event.StrikeRoll == nil {
			continue
		}
		record := strikeRollFileRecord{
			RoomToken: formatToken(room.JoinToken), RoomID: room.ID, Turn: room.Turn,
			RecordedAt: recordedAt, StrikeRollLog: *event.StrikeRoll,
		}
		data, err := json.Marshal(record)
		if err != nil {
			log.Printf("编码空袭骰子日志失败（房间%s）：%v", room.ID, err)
			return
		}
		output.Write(data)
		output.WriteByte('\n')
	}
	if output.Len() == 0 {
		return
	}
	dir := filepath.Join(s.logDir, token)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Printf("创建空袭骰子日志目录失败（房间%s）：%v", room.ID, err)
		return
	}
	file, err := os.OpenFile(filepath.Join(dir, "strike-rolls.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Printf("打开空袭骰子日志失败（房间%s）：%v", room.ID, err)
		return
	}
	defer file.Close()
	if _, err := file.Write(output.Bytes()); err != nil {
		log.Printf("写入空袭骰子日志失败（房间%s）：%v", room.ID, err)
	}
}
