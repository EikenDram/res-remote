package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/EikenDram/res-remote/core/pkg/agent"
	"github.com/EikenDram/res-remote/core/pkg/agent/model"
)

func main() {
	cfgPath, err := model.ConfigPath()
	if err != nil {
		log.Fatal(err)
	}

	var cfg model.AgentConfig
	if b, err := os.ReadFile(cfgPath); err == nil {
		if err := json.Unmarshal(b, &cfg); err != nil {
			log.Fatal("parse config:", err)
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	a, err := agent.Start(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}

	<-ctx.Done()
	a.Stop()
}
