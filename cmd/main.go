package main

import (
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/alertrule"
	"smart-alert-aggregator/internal/api"
	"smart-alert-aggregator/internal/auth"
	"smart-alert-aggregator/internal/config"
	"smart-alert-aggregator/internal/datasource"
	"smart-alert-aggregator/internal/engine"
	"smart-alert-aggregator/internal/group"
	"smart-alert-aggregator/internal/history"
	"smart-alert-aggregator/internal/mute"
	"smart-alert-aggregator/internal/notifier"
	"smart-alert-aggregator/internal/webhook"
	"smart-alert-aggregator/web"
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

	muteStore, err := mute.NewStore(cfg.Mute.StorePath)
	if err != nil {
		log.Fatalf("load mute store: %v", err)
	}
	log.Printf("mute store: %s (%d rule(s))", muteStore.Path(), muteStore.CountActive())

	authStore, err := auth.NewStore(cfg.Auth.StorePath, cfg.Auth.SessionTTL.Duration)
	if err != nil {
		log.Fatalf("load auth store: %v", err)
	}
	log.Printf("auth store: %s", authStore.Path())

	dsStore, err := datasource.NewStore(cfg.Datasource.StorePath)
	if err != nil {
		log.Fatalf("load datasource store: %v", err)
	}
	log.Printf("datasource store: %s (%d source(s))", dsStore.Path(), len(dsStore.List()))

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

	ruleStore, err := alertrule.NewStore(cfg.AlertRule.StorePath)
	if err != nil {
		log.Fatalf("load alert rule store: %v", err)
	}
	log.Printf("alert rule store: %s (%d rule(s))", ruleStore.Path(), len(ruleStore.List()))

	groupStore, err := group.NewStore(cfg.Group.StorePath)
	if err != nil {
		log.Fatalf("load group store: %v", err)
	}
	log.Printf("group store: %s (%d group(s))", groupStore.Path(), len(groupStore.List()))

	aggregator := engine.NewAggregator(cfg, notifiers, muteStore, histStore)
	aggregator.SetGroups(groupStore)
	evaluator := alertrule.NewEvaluator(ruleStore, dsStore, aggregator, cfg.AlertRule.EvalInterval.Duration)
	evaluator.Start()

	receiver := webhook.NewReceiver(aggregator)
	ui := api.New(cfg, *configPath, overlayPath, aggregator, muteStore, authStore, dsStore, ruleStore, evaluator, groupStore)

	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery(), gin.Logger())
	receiver.Register(router)
	ui.Register(router)
	mountUI(router)

	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	log.Printf("Smart Alert Aggregator listening on %s (wait_time=%s max_wait=%s cooldown=%s)",
		addr, cfg.Aggregation.WaitTime.Duration, cfg.Aggregation.MaxWait.Duration, cfg.Notification.Cooldown.Duration)
	log.Printf("dashboard UI: http://127.0.0.1%s/", addr)

	go func() {
		if err := router.Run(addr); err != nil {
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

func mountUI(router *gin.Engine) {
	staticFS, err := fs.Sub(web.Static, "static")
	if err != nil {
		log.Fatalf("embed static: %v", err)
	}
	router.StaticFS("/static", http.FS(staticFS))
	router.GET("/login.html", func(c *gin.Context) {
		data, err := fs.ReadFile(staticFS, "login.html")
		if err != nil {
			c.String(http.StatusInternalServerError, "login ui missing")
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", data)
	})
	router.GET("/", func(c *gin.Context) {
		data, err := fs.ReadFile(staticFS, "index.html")
		if err != nil {
			c.String(http.StatusInternalServerError, "ui missing")
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", data)
	})
}
