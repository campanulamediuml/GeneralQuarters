package bot

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log"
	"sync"
	"testing"
	"time"

	"generalquarters/internal/game"
)

func newMockCLIClient(t *testing.T, handler func(req rpcRequest) rpcResponse) *cliClient {
	t.Helper()
	clientInR, clientInW := io.Pipe()
	clientOutR, clientOutW := io.Pipe()
	client := &cliClient{
		stdin:   clientInW,
		pending: map[string]chan rpcResponse{},
		done:    make(chan struct{}),
	}
	go client.readResponses(clientOutR)
	go func() {
		defer close(client.done)
		defer clientOutW.Close()
		scanner := bufio.NewScanner(clientInR)
		scanner.Buffer(make([]byte, 64*1024), 2<<20)
		for scanner.Scan() {
			var req rpcRequest
			if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
				continue
			}
			resp := handler(req)
			resp.ID = req.ID
			data, _ := json.Marshal(resp)
			_, _ = clientOutW.Write(append(data, '\n'))
		}
	}()
	t.Cleanup(func() {
		_ = clientInW.Close()
		_ = clientInR.Close()
		_ = clientOutR.Close()
	})
	return client
}

func mustRaw(t *testing.T, v any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestLoadSnapshotRetriesOnRevisionSkew(t *testing.T) {
	var mu sync.Mutex
	revision := int64(10)
	fleetsReads := 0
	client := newMockCLIClient(t, func(req rpcRequest) rpcResponse {
		if req.Method != "gq_state" {
			return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{})}
		}
		params, _ := req.Params.(map[string]any)
		section, _ := params["section"].(string)
		mu.Lock()
		defer mu.Unlock()
		if section == "" {
			return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{
				"revision": revision,
				"room_id":  "r1",
				"turn":     86,
				"phase":    game.PhaseBattle,
				"you":      map[string]any{"faction": "A"},
			})}
		}
		if section == "fleets" {
			fleetsReads++
			if fleetsReads == 1 {
				// 第 1 次读 fleets 时仍是旧 revision=10（空舰队），随后模拟 WS 推到 revision=11
				rev := revision
				revision = 11
				return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{
					"revision": rev,
					"items":    []game.FleetGroup{},
				})}
			}
			return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{
				"revision": revision,
				"items":    []game.FleetGroup{{ID: "a-cv-enterprise", FleetID: "TF16", Faction: "A", Coord: "1660"}},
			})}
		}
		if section == "entry" {
			return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{
				"revision": revision,
				"value":    Entry{Available: false, Deploying: revision >= 11},
			})}
		}
		return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{
			"revision": revision,
			"value":    nil,
		})}
	})

	snap, err := loadSnapshot(context.Background(), client)
	if err != nil {
		t.Fatalf("loadSnapshot failed: %v", err)
	}
	if snap.Revision != 11 {
		t.Fatalf("expected atomic revision 11, got %d", snap.Revision)
	}
	if !snap.Entry.Deploying || len(snap.OwnFleets()) != 1 {
		t.Fatalf("expected consistent deploying snapshot with TF16, got deploying=%v fleets=%d", snap.Entry.Deploying, len(snap.OwnFleets()))
	}
}

type stubEntryStrategy struct {
	sawFleetsOnDeploy int
}

func (s *stubEntryStrategy) Name() string { return "stub_entry" }
func (s *stubEntryStrategy) ShouldEnter(snapshot *Snapshot, _ *Memory) bool {
	return snapshot.Entry.Available
}
func (s *stubEntryStrategy) Plan(snapshot *Snapshot, _ *Memory) []game.Order {
	if snapshot.Entry.Deploying {
		s.sawFleetsOnDeploy = len(snapshot.OwnFleets())
		orders := []game.Order{}
		for _, f := range snapshot.OwnFleets() {
			orders = append(orders, game.Order{Type: "SET_MOVE", UnitID: f.ID, Coord: "1558"})
		}
		orders = append(orders, game.Order{Type: "CONFIRM_ENTRY"})
		return orders
	}
	return nil
}

func TestRunnerMidwayEntryWaitsForDeployingSnapshotAndDoesNotDoubleReady(t *testing.T) {
	// 状态机模拟真实 WS 异步延迟：
	// stage 0: turn=86, available=true, deploying=false, fleets=[]
	// BEGIN_ENTRY 后不立刻切 stage，等 gq_wait 才推进到 stage 1 (turn=86, deploying=true, fleets=[TF16])
	// gq_ready(turn=86) 后先落到 stage 2（模拟 CONFIRM_ENTRY 迟到推送：turn=86, locked=true, ready=false）
	// 再下一次 gq_wait 推进到 stage 3（turn=87, outcome!=nil，对局结束）
	var mu sync.Mutex
	stage := 0
	beganEntry := false
	readyCalls := 0
	commands := []string{}

	client := newMockCLIClient(t, func(req rpcRequest) rpcResponse {
		mu.Lock()
		defer mu.Unlock()
		switch req.Method {
		case "gq_command":
			params, _ := req.Params.(map[string]any)
			typ, _ := params["type"].(string)
			commands = append(commands, typ)
			if typ == "BEGIN_ENTRY" {
				beganEntry = true
			}
			return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{"accepted": true})}
		case "gq_ready":
			readyCalls++
			if readyCalls > 1 {
				return rpcResponse{OK: false, Error: &RPCError{Message: "本回合已经结算", Kind: "domain", Status: 409}}
			}
			// 模拟服务端虽已结算到 Turn 87，但 CLI 本地还停留在 CONFIRM_ENTRY 的 Turn 86 locked=true, ready=false 推送
			stage = 2
			return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{"ok": true})}
		case "gq_wait":
			if stage == 0 && beganEntry {
				stage = 1
			} else if stage == 2 {
				stage = 3
			}
			return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{"changed": true})}
		case "gq_state":
			params, _ := req.Params.(map[string]any)
			section, _ := params["section"].(string)
			rev := int64(stage + 1)
			turn := 86
			if stage >= 3 {
				turn = 87
			}
			var outcome *game.GameOutcome
			if stage >= 3 {
				outcome = &game.GameOutcome{Winner: "A", Reason: "done"}
			}
			if section == "" {
				return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{
					"revision": rev,
					"room_id":  "r-midway",
					"turn":     turn,
					"phase":    game.PhaseBattle,
					"you":      map[string]any{"faction": "A", "ready": false},
					"outcome":  outcome,
				})}
			}
			switch section {
			case "fleets":
				fleets := []game.FleetGroup{}
				if stage >= 1 {
					fleets = append(fleets, game.FleetGroup{ID: "a-cv-enterprise", FleetID: "TF16", Faction: "A", Coord: "1660", LegalMoves: []string{"1558"}})
				}
				return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{"revision": rev, "items": fleets})}
			case "entry":
				entry := Entry{Available: stage == 0, Deploying: stage == 1, Locked: stage == 2}
				return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{"revision": rev, "value": entry})}
			default:
				return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{"revision": rev, "value": nil})}
			}
		default:
			return rpcResponse{OK: true, Result: mustRaw(t, map[string]any{})}
		}
	})

	strategy := &stubEntryStrategy{}
	stateDir := t.TempDir()
	runner := &Runner{
		config:   Config{StateDir: stateDir, Faction: "A", Strategy: strategy},
		client:   client,
		memory:   &Memory{},
		logger:   log.New(io.Discard, "", 0),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 复用 Run 主循环的核心逻辑：通过临时绕开 startCLI 不可行，我们直接用 RunWithClient 测试主循环
	if err := runner.runLoop(ctx); err != nil {
		t.Fatalf("runLoop failed: %v", err)
	}
	if readyCalls != 1 {
		t.Fatalf("expected exactly 1 ready call on turn 86, got %d", readyCalls)
	}
	if strategy.sawFleetsOnDeploy != 1 {
		t.Fatalf("expected strategy to see TF16 on entry deployment, got %d", strategy.sawFleetsOnDeploy)
	}
	wantCmds := []string{"BEGIN_ENTRY", "SET_MOVE", "CONFIRM_ENTRY"}
	if len(commands) != len(wantCmds) {
		t.Fatalf("unexpected commands %v, want %v", commands, wantCmds)
	}
	for i := range wantCmds {
		if commands[i] != wantCmds[i] {
			t.Fatalf("command[%d] = %s, want %s (all=%v)", i, commands[i], wantCmds[i], commands)
		}
	}
}
