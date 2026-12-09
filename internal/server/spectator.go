package server

import (
	"context"
	"encoding/json"
	"sync"
)

type spectatorWorker struct {
	server    *Server
	roomID    string
	joins     chan *wsClient
	refreshes chan struct{}
	stopCh    chan struct{}
	stopOnce  sync.Once
	previous  map[string]any
	meta      diffCache
}

func newSpectatorWorker(server *Server, roomID string) *spectatorWorker {
	return &spectatorWorker{
		server: server, roomID: roomID, joins: make(chan *wsClient, 128), refreshes: make(chan struct{}, 1),
		stopCh: make(chan struct{}), meta: newDiffCache(),
	}
}

func (s *Server) spectatorWorker(roomID string) *spectatorWorker {
	if worker, ok := s.spectators.Load(roomID); ok {
		return worker.(*spectatorWorker)
	}
	worker := newSpectatorWorker(s, roomID)
	actual, loaded := s.spectators.LoadOrStore(roomID, worker)
	if loaded {
		return actual.(*spectatorWorker)
	}
	go worker.run()
	return worker
}

func (s *Server) publishSpectator(roomID string) {
	if s.hub.spectatorCount(roomID) == 0 {
		return
	}
	s.spectatorWorker(roomID).refresh()
}

func (s *Server) joinSpectator(client *wsClient) {
	worker := s.spectatorWorker(client.roomID)
	select {
	case worker.joins <- client:
	case <-worker.stopCh:
		client.fail("观战服务已关闭，请刷新重试")
	}
}

func (s *Server) stopSpectatorIfEmpty(roomID string) {
	if s.hub.spectatorCount(roomID) > 0 {
		return
	}
	if worker, ok := s.spectators.LoadAndDelete(roomID); ok {
		worker.(*spectatorWorker).stop()
	}
}

func (w *spectatorWorker) refresh() {
	select {
	case w.refreshes <- struct{}{}:
	default:
	}
}

func (w *spectatorWorker) stop() {
	w.stopOnce.Do(func() { close(w.stopCh) })
}

func (w *spectatorWorker) run() {
	for {
		select {
		case client := <-w.joins:
			w.join(client)
		case <-w.refreshes:
			w.publish()
		case <-w.stopCh:
			return
		}
	}
}

func (w *spectatorWorker) load() (map[string]any, error) {
	ctx := context.Background()
	room, err := w.server.store.Room(ctx, w.roomID)
	if err != nil {
		return nil, err
	}
	players, err := w.server.store.Players(ctx, w.roomID)
	if err != nil {
		return nil, err
	}
	return w.server.spectateView(ctx, room, players)
}

func (w *spectatorWorker) join(client *wsClient) {
	view := w.previous
	if view == nil {
		loaded, err := w.load()
		if err != nil {
			client.fail("读取观战视图失败")
			return
		}
		view = loaded
		w.previous = view
	}
	frame, err := json.Marshal(map[string]any{"type": "snapshot", "view": view})
	if err != nil {
		client.fail("观战视图编码失败")
		return
	}
	if !client.enqueue(frame) {
		_ = client.conn.Close()
		return
	}
	client.synced.Store(true)
}

func (w *spectatorWorker) publish() {
	view, err := w.load()
	if err != nil {
		return
	}
	if w.previous != nil {
		if patch := diffViewWith(w.meta, w.previous, view); patch != any(patchNone) {
			if frame, err := json.Marshal(map[string]any{"type": "snapshot", "patch": patch}); err == nil {
				w.server.hub.deliverSpectators(w.roomID, frame)
			}
		}
	}
	w.previous = view
}
