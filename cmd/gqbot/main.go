package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"generalquarters/internal/bot"
)

func main() {
	cliPath := flag.String("cli", envOr("GQ_CLI_PATH", ".gq/bin/gqcli"), "gqcli路径")
	server := flag.String("server", envOr("GQ_SERVER", "http://127.0.0.1:8100"), "GQ服务端地址")
	stateDir := flag.String("state-dir", os.Getenv("GQ_BOT_STATE_DIR"), "Bot独立状态目录")
	token := flag.String("token", os.Getenv("GQ_ROOM_TOKEN"), "新对局的房间token；恢复时留空")
	faction := flag.String("faction", "A", "阵营A或B")
	name := flag.String("name", "GQ Bot", "玩家名称")
	profile := flag.String("profile", "coral", "策略变体：coral、coral_japan、coral_us、midway_japan、midway_us、santa_cruz_japan、santa_cruz_us、marianas_japan、marianas_us、symmetric_japan或default")
	turnLimit := flag.Int("turn-limit", 0, "最多决策多少个回合，0为不限")
	flag.Parse()
	if *stateDir == "" {
		*stateDir = ".gq/bot-" + *faction
	}
	strategy, err := bot.NewStrategy(*profile)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	runner := bot.NewRunner(bot.Config{CLIPath: *cliPath, Server: *server, StateDir: *stateDir, Token: *token, Faction: *faction, Name: *name, Strategy: strategy, TurnLimit: *turnLimit})
	if err := runner.Run(ctx); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
