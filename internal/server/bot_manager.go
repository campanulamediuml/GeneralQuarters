package server

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"generalquarters/internal/store"
)

const botPlayerName = "GQ Bot"

type botRequest struct {
	token    string
	scenario string
}

type botProcess struct {
	cancel    context.CancelFunc
	running   bool
	completed bool
}

type botManager struct {
	mu        sync.Mutex
	store     *store.Store
	logDir    string
	serverURL string
	pending   map[string]botRequest
	processes map[string]*botProcess
}

func newBotManager(database *store.Store, logDir string) *botManager {
	return &botManager{store: database, logDir: logDir, serverURL: "http://127.0.0.1:8100", pending: map[string]botRequest{}, processes: map[string]*botProcess{}}
}

func (m *botManager) setServerURL(value string) {
	m.mu.Lock()
	m.serverURL = value
	m.mu.Unlock()
}

func (m *botManager) request(roomID, token, scenario string) error {
	if _, _, err := botExecutables(); err != nil {
		return err
	}
	m.mu.Lock()
	m.pending[roomID] = botRequest{token: token, scenario: scenario}
	m.mu.Unlock()
	return nil
}

func (m *botManager) humanJoined(roomID, faction string) {
	m.mu.Lock()
	request, ok := m.pending[roomID]
	delete(m.pending, roomID)
	m.mu.Unlock()
	if !ok {
		return
	}
	opponent := "B"
	if faction == "B" {
		opponent = "A"
	}
	if err := m.start(roomID, request.token, opponent, request.scenario); err != nil {
		log.Printf("房间 %s 启动敌对Bot失败：%v", roomID, err)
	}
}

func (m *botManager) start(roomID, token, faction, scenario string) error {
	m.mu.Lock()
	if process := m.processes[roomID]; process != nil && (process.running || process.completed) {
		m.mu.Unlock()
		return nil
	}
	botPath, cliPath, err := botExecutables()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	serverURL := m.serverURL
	m.mu.Unlock()

	profile := botProfile(scenario, faction)
	stateDir := filepath.Join(m.logDir, "bots", roomID)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	logPath := filepath.Join(stateDir, "process.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	command := exec.CommandContext(ctx, botPath,
		"-cli", cliPath,
		"-server", serverURL,
		"-state-dir", stateDir,
		"-token", token,
		"-faction", faction,
		"-name", botPlayerName,
		"-profile", profile,
	)
	command.Stdout = logFile
	command.Stderr = logFile
	if err := command.Start(); err != nil {
		cancel()
		logFile.Close()
		return err
	}
	process := &botProcess{cancel: cancel, running: true}
	m.mu.Lock()
	m.processes[roomID] = process
	m.mu.Unlock()
	go func() {
		err := command.Wait()
		logFile.Close()
		m.mu.Lock()
		process.running = false
		process.completed = err == nil
		m.mu.Unlock()
		if err != nil {
			log.Printf("房间 %s 敌对Bot退出：%v", roomID, err)
		}
	}()
	log.Printf("房间 %s 已启动%s阵营敌对Bot（%s）", roomID, faction, profile)
	return nil
}

func (m *botManager) stop(roomID string) {
	m.mu.Lock()
	process := m.processes[roomID]
	delete(m.processes, roomID)
	// 还没等到玩家进房就作废的请求一起丢掉，否则之后有人加进来会凭一条旧请求启动 Bot。
	delete(m.pending, roomID)
	m.mu.Unlock()
	if process != nil {
		process.cancel()
	}
}

func (m *botManager) sync(ctx context.Context) {
	rows, err := m.storeQuery(ctx)
	if err != nil {
		log.Printf("检查敌对Bot房间失败：%v", err)
		return
	}
	desired := map[string]botPlayer{}
	for _, row := range rows {
		desired[row.roomID] = row
	}
	m.mu.Lock()
	for roomID, process := range m.processes {
		if _, ok := desired[roomID]; !ok {
			process.cancel()
			delete(m.processes, roomID)
		}
	}
	m.mu.Unlock()
	for roomID, player := range desired {
		m.mu.Lock()
		process := m.processes[roomID]
		running := process != nil && (process.running || process.completed)
		m.mu.Unlock()
		if running {
			continue
		}
		if err := m.start(roomID, player.token, player.faction, player.scenario); err != nil {
			log.Printf("房间 %s 恢复敌对Bot失败：%v", roomID, err)
		}
	}
}

type botPlayer struct {
	roomID   string
	token    string
	faction  string
	scenario string
}

func (m *botManager) storeQuery(ctx context.Context) ([]botPlayer, error) {
	rows, err := m.store.DB.QueryContext(ctx, `SELECT r.id,r.join_token,r.scenario_id,p.faction FROM rooms r JOIN players p ON p.room_id=r.id WHERE p.name=? AND r.status='running' AND EXISTS(SELECT 1 FROM players h WHERE h.room_id=r.id AND h.name<>? AND h.connected=1)`, botPlayerName, botPlayerName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []botPlayer{}
	for rows.Next() {
		var player botPlayer
		if err := rows.Scan(&player.roomID, &player.token, &player.scenario, &player.faction); err != nil {
			return nil, err
		}
		result = append(result, player)
	}
	return result, rows.Err()
}

func botProfile(scenario, faction string) string {
	if scenario == "_coral_real" {
		if faction == "B" {
			return "coral_japan"
		}
		return "coral_us"
	}
	if scenario == "_midway" {
		if faction == "B" {
			return "midway_japan"
		}
		return "midway_us"
	}
	if scenario == "_santa_cruz" {
		if faction == "B" {
			return "santa_cruz_japan"
		}
		return "santa_cruz_us"
	}
	if scenario == "_symmetric" {
		if faction == "B" {
			return "symmetric_japan"
		}
		return "symmetric_us"
	}
	if scenario == "_marianas" || scenario == "_marianas_historical" {
		if faction == "B" {
			return "marianas_japan"
		}
		return "marianas_us"
	}
	return "default"
}

func botExecutables() (string, string, error) {
	botPath, err := botExecutable("gqbot")
	if err != nil {
		return "", "", err
	}
	cliPath, err := botExecutable("gqcli")
	if err != nil {
		return "", "", err
	}
	return botPath, cliPath, nil
}

func botExecutable(name string) (string, error) {
	candidate := filepath.Join(".gq", "bin", name)
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
		return candidate, nil
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("找不到%s，请先构建或安装该程序", name)
	}
	return path, nil
}

func (s *Server) SetBotServerURL(value string) {
	s.bots.setServerURL(value)
}

func (s *Server) StartBotManager(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				s.bots.mu.Lock()
				for _, process := range s.bots.processes {
					process.cancel()
				}
				s.bots.mu.Unlock()
				return
			case <-ticker.C:
				s.bots.sync(ctx)
			}
		}
	}()
}
