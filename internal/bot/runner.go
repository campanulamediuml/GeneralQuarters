package bot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"generalquarters/internal/game"
)

type Strategy interface {
	Name() string
	Plan(*Snapshot, *Memory) []game.Order
}

type EntryPlanner interface {
	ShouldEnter(*Snapshot, *Memory) bool
}

type Config struct {
	CLIPath   string
	Server    string
	StateDir  string
	Token     string
	Faction   string
	Name      string
	Strategy  Strategy
	TurnLimit int
}

type Runner struct {
	config      Config
	client      *cliClient
	memory      *Memory
	logger      *log.Logger
	logFile     *os.File
	decisions   int
	decisionKey string
}

func NewRunner(config Config) *Runner {
	return &Runner{config: config}
}

func (r *Runner) Run(ctx context.Context) error {
	if r.config.Strategy == nil {
		return errors.New("缺少Bot策略")
	}
	if err := os.MkdirAll(r.config.StateDir, 0o700); err != nil {
		return err
	}
	logFile, err := os.OpenFile(filepath.Join(r.config.StateDir, "decisions.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	r.logFile = logFile
	defer logFile.Close()
	r.logger = log.New(logFile, "", 0)
	r.memory, err = loadMemory(r.config.StateDir)
	if err != nil {
		return err
	}
	r.client, err = startCLI(ctx, r.config.CLIPath, r.config.Server, r.config.StateDir)
	if err != nil {
		return err
	}
	defer r.client.close()
	if err := r.restoreOrJoin(ctx); err != nil {
		return err
	}
	return r.runLoop(ctx)
}

func (r *Runner) runLoop(ctx context.Context) error {
	lastReadyTurnKey := ""
	for {
		snapshot, err := loadSnapshot(ctx, r.client)
		if err != nil {
			return err
		}
		if snapshot.Outcome != nil {
			r.record(DecisionLog{Time: time.Now(), Turn: snapshot.Turn, Phase: snapshot.Phase, Note: "对局结束"})
			return nil
		}
		turnKey := fmt.Sprintf("%s/%d", snapshot.Phase, snapshot.Turn)
		key := fmt.Sprintf("%s/deploying=%t/locked=%t", turnKey, snapshot.Entry.Deploying, snapshot.Entry.Locked)
		r.decisionKey = key
		if snapshot.You.Ready || turnKey == lastReadyTurnKey {
			if err := r.wait(ctx); err != nil {
				return err
			}
			continue
		}
		if snapshot.Entry.Available && !snapshot.Entry.Deploying && !snapshot.Entry.Locked {
			shouldEnter := true
			if planner, ok := r.config.Strategy.(EntryPlanner); ok {
				r.memory.Update(snapshot)
				shouldEnter = planner.ShouldEnter(snapshot, r.memory)
			}
			if shouldEnter {
				baseRevision := snapshot.Revision
				if err := r.execute(ctx, game.Order{Type: "BEGIN_ENTRY"}); err != nil {
					return err
				}
				if err := r.waitForSnapshot(ctx, func(next *Snapshot) bool {
					return next.Outcome != nil ||
						next.Turn != snapshot.Turn ||
						next.Phase != snapshot.Phase ||
						next.Entry.Deploying ||
						next.Entry.Locked ||
						(baseRevision > 0 && next.Revision > baseRevision && !next.Entry.Available)
				}); err != nil {
					return err
				}
				continue
			}
		}
		orders := r.config.Strategy.Plan(snapshot, r.memory)
		if snapshot.Entry.Locked {
			orders = nil
		}
		entry := DecisionLog{Time: time.Now(), Turn: snapshot.Turn, Phase: snapshot.Phase, Strategy: r.config.Strategy.Name(), Note: r.memory.Rationale, Orders: orders}
		for _, order := range orders {
			err := r.execute(ctx, order)
			entry.Results = append(entry.Results, CommandResult{Order: order, Error: errorText(err)})
			if err != nil && !isDomainError(err) {
				r.record(entry)
				return err
			}
		}
		if err := r.ready(ctx); err != nil {
			entry.Note = "ready失败"
			r.record(entry)
			return err
		}
		r.decisions++
		r.record(entry)
		if err := r.memory.save(r.config.StateDir); err != nil {
			return err
		}
		lastReadyTurnKey = turnKey
		if r.config.TurnLimit > 0 && r.decisions >= r.config.TurnLimit {
			return nil
		}
	}
}

func (r *Runner) restoreOrJoin(ctx context.Context) error {
	_, err := loadSnapshot(ctx, r.client)
	if err == nil {
		return nil
	}
	var rpcError *RPCError
	if !errors.As(err, &rpcError) || rpcError.Kind != "state" {
		return err
	}
	if r.config.Token == "" {
		return errors.New("新Bot需要房间token；恢复已有Bot时必须复用原状态目录")
	}
	faction := r.config.Faction
	if faction == "" {
		faction = "A"
	}
	name := r.config.Name
	if name == "" {
		name = "GQ Bot"
	}
	var result any
	return r.client.call(ctx, "gq_join", map[string]any{"token": r.config.Token, "faction": faction, "name": name}, &result)
}

func (r *Runner) wait(ctx context.Context) error {
	var result any
	return r.client.call(ctx, "gq_wait", map[string]any{"timeout_ms": 30000}, &result)
}

func (r *Runner) waitForSnapshot(ctx context.Context, ready func(*Snapshot) bool) error {
	for {
		snapshot, err := loadSnapshot(ctx, r.client)
		if err != nil {
			return err
		}
		if ready(snapshot) {
			return nil
		}
		if err := r.wait(ctx); err != nil {
			return err
		}
	}
}

func (r *Runner) execute(ctx context.Context, order game.Order) error {
	params := map[string]any{"type": order.Type}
	data, _ := json.Marshal(order)
	_ = json.Unmarshal(data, &params)
	delete(params, "command_id")
	delete(params, "base_turn")
	var result any
	key := sha256.Sum256(append([]byte(r.decisionKey+"\x00"), data...))
	requestID := "command-" + hex.EncodeToString(key[:12])
	return r.client.callID(ctx, requestID, "gq_command", params, &result)
}

func (r *Runner) ready(ctx context.Context) error {
	var result any
	return r.client.call(ctx, "gq_ready", map[string]any{"ready": true}, &result)
}

type DecisionLog struct {
	Time     time.Time       `json:"time"`
	Turn     int             `json:"turn"`
	Phase    string          `json:"phase"`
	Strategy string          `json:"strategy,omitempty"`
	Note     string          `json:"note,omitempty"`
	Orders   []game.Order    `json:"orders,omitempty"`
	Results  []CommandResult `json:"results,omitempty"`
}

type CommandResult struct {
	Order game.Order `json:"order"`
	Error string     `json:"error,omitempty"`
}

func (r *Runner) record(entry DecisionLog) {
	data, err := json.Marshal(entry)
	if err == nil {
		r.logger.Printf("%s", data)
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func isDomainError(err error) bool {
	var rpcError *RPCError
	return errors.As(err, &rpcError) && (rpcError.Kind == "domain" || rpcError.Kind == "validation" || rpcError.Kind == "not_found")
}
