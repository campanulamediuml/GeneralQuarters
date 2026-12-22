package server

import (
	"database/sql"
	"net/http"
	"strconv"

	"generalquarters/internal/game"
	"generalquarters/internal/store"
)

func (s *Server) listReplays(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 50 {
			writeError(w, http.StatusBadRequest, "limit 必须是 1–50")
			return
		}
		limit = parsed
	}
	replays, err := s.store.RecentReplays(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取回放列表失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"replays": replays})
}

func (s *Server) replayTurn(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("roomID")
	turn, err := strconv.Atoi(r.PathValue("turn"))
	if err != nil || turn < 1 {
		writeError(w, http.StatusBadRequest, "回放回合无效")
		return
	}
	latestTurn, err := s.store.ReplayLatestTurn(r.Context(), roomID)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "对局不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取回放信息失败")
		return
	}
	if turn > latestTurn {
		writeError(w, http.StatusNotFound, "该回合还没有快照")
		return
	}
	state, err := s.store.LoadTurnState(r.Context(), roomID, turn)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取回放快照失败")
		return
	}
	game.EnsureAviation(&state)
	game.NormalizeFleetNames(&state)
	game.NormalizeFleetContactIDs(&state)
	game.NormalizeAirfieldHangar(&state)
	game.NormalizeLoadouts(&state)
	game.EnsureWindField(&state)
	game.EnsureWeather(&state)
	players, err := s.store.Players(r.Context(), roomID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取回放玩家失败")
		return
	}
	events, err := s.store.ReplayEvents(r.Context(), roomID, turn)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取回放战报失败")
		return
	}
	room := store.Room{ID: roomID, Status: "replay", Turn: turn, State: state}
	view := buildSpectateView(room, playersSnapshot(players), events)
	view["display"] = s.display
	view["replay"] = map[string]any{"earliest_turn": 1, "latest_turn": latestTurn}
	writeJSON(w, http.StatusOK, view)
}
