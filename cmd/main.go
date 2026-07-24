package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"smart-alert-aggregator/internal/alertrule"
	"smart-alert-aggregator/internal/config"
	"smart-alert-aggregator/internal/controller"
	"smart-alert-aggregator/internal/engine"
	"smart-alert-aggregator/internal/history"
	"smart-alert-aggregator/internal/model"
	"smart-alert-aggregator/internal/notifier"
	"smart-alert-aggregator/internal/redisx"
	"smart-alert-aggregator/internal/router"
	"smart-alert-aggregator/internal/service"
	"smart-alert-aggregator/internal/target"
)

func main() {
	configPath := flag.String("config", "config/config.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	overlayPath := config.NotificationOverlayPath(cfg.Mute.StorePath)
	if applied, err := config.ApplyNotificationOverlay(overlayPath, cfg); err != nil {
		log.Fatalf("load notification overlay: %v", err)
	} else if applied {
		log.Printf("notification overlay loaded: %s", overlayPath)
	}

	if !cfg.Redis.Enabled {
		log.Fatalf("redis.enabled must be true (sessions + notify cooldown require Redis)")
	}
	rdb, err := redisx.New(cfg.Redis)
	if err != nil {
		log.Fatalf("connect redis: %v", err)
	}
	defer func() { _ = rdb.Close() }()
	log.Printf("redis: %s db=%d prefix=%s", cfg.Redis.Addr, cfg.Redis.DB, rdb.Prefix())

	sessionStore := redisx.NewSessionStore(rdb, cfg.Auth.SessionTTL.Duration)
	cooldownStore := redisx.NewCooldownStore(rdb)

	db, err := model.Open(cfg.Database.Path)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	log.Printf("database: %s (gorm/sqlite)", cfg.Database.Path)

	muteSvc, err := service.NewMuteService(db, cfg.Mute.StorePath)
	if err != nil {
		log.Fatalf("load mute service: %v", err)
	}
	log.Printf("mute rules: %d active", muteSvc.CountActive())

	authSvc, err := service.NewAuthService(db, cfg.Auth.SessionTTL.Duration, cfg.Auth.StorePath, sessionStore)
	if err != nil {
		log.Fatalf("load auth service: %v", err)
	}
	log.Printf("auth: users/roles in database; sessions in Redis (ttl=%s)", cfg.Auth.SessionTTL.Duration)

	dsSvc, err := service.NewDatasourceService(db, cfg.Datasource.StorePath)
	if err != nil {
		log.Fatalf("load datasource service: %v", err)
	}
	log.Printf("datasources: %d", len(dsSvc.List()))

	histStore, err := history.NewStore(cfg.History.DBPath, cfg.History.RetainDays)
	if err != nil {
		log.Fatalf("load history db: %v", err)
	}
	log.Printf("history db: %s (retain %d days)", histStore.Path(), cfg.History.RetainDays)
	histStop := make(chan struct{})
	histStore.StartRetentionLoop(histStop)

	notifiers := notifier.BuildNotifiers(cfg)
	if len(notifiers) == 0 {
		log.Printf("WARNING: no notification channels enabled — alerts will be aggregated but NOT sent")
		log.Printf("WARNING: set notification.channels.<feishu|dingtalk|wechat>.enabled=true and a real webhook_url")
	} else {
		names := make([]string, 0, len(notifiers))
		for _, n := range notifiers {
			names = append(names, n.Name())
		}
		log.Printf("enabled notifiers: %v", names)
	}

	ruleSvc, err := service.NewRuleService(db, cfg.AlertRule.StorePath)
	if err != nil {
		log.Fatalf("load alert rule service: %v", err)
	}
	log.Printf("alert rules: %d", len(ruleSvc.List()))

	groupSvc, err := service.NewGroupService(db, cfg.Group.StorePath)
	if err != nil {
		log.Fatalf("load group service: %v", err)
	}
	log.Printf("groups: %d", len(groupSvc.List()))

	tagSvc, err := service.NewTagService(db, cfg.Tag.StorePath)
	if err != nil {
		log.Fatalf("load tag service: %v", err)
	}
	log.Printf("tags: %d", len(tagSvc.List("")))
	discoverer := target.New(dsSvc)

	aggregator := engine.NewAggregator(cfg, notifiers, muteSvc, histStore, cooldownStore)
	aggregator.SetGroups(groupSvc)
	aggregator.SetTags(tagSvc)
	evaluator := alertrule.NewEvaluator(ruleSvc, dsSvc, aggregator, cfg.AlertRule.EvalInterval.Duration)
	evaluator.Start()

	ui := controller.New(cfg, *configPath, overlayPath, aggregator, muteSvc, authSvc, dsSvc, ruleSvc, evaluator, groupSvc, tagSvc, discoverer)

	r := router.New(cfg, ui)

	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	log.Printf("Smart Alert Aggregator listening on %s (wait_time=%s max_wait=%s cooldown=%s)",
		addr, cfg.Aggregation.WaitTime.Duration, cfg.Aggregation.MaxWait.Duration, cfg.Notification.Cooldown.Duration)
	log.Printf("API: http://127.0.0.1%s/api/v1  UI dir: %s  (dev SPA: cd frontend && npm run dev)", addr, cfg.Server.UIDir)

	go func() {
		if err := r.Run(addr); err != nil {
			log.Fatalf("server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	close(histStop)
	evaluator.Stop()
	log.Printf("shutting down, flushing buffered alerts...")
	aggregator.FlushNow()
	_ = histStore.Close()
	log.Printf("bye")
}
