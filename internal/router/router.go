// Package router owns the HTTP route table.
// Call chain: router → controller → service (router never imports service).
package router

import (
	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/auth"
	"smart-alert-aggregator/internal/config"
	"smart-alert-aggregator/internal/controller"
	"smart-alert-aggregator/internal/middleware"
)

// New builds the gin engine with API routes and optional SPA hosting.
func New(cfg *config.Config, h *controller.Handler) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery(), gin.Logger(), middleware.CORS(cfg.Server.CORSOrigins))

	r.GET("/healthz", h.Healthz)

	api := r.Group("/api/v1")

	// Public
	api.POST("/webhook/alertmanager", h.HandleAlertmanager)
	api.POST("/auth/login", h.Login)
	api.GET("/brand", h.GetBrand)

	// Authenticated
	authed := api.Group("")
	authed.Use(h.AuthMiddleware())
	{
		authed.POST("/auth/logout", h.Logout)
		authed.GET("/auth/me", h.Me)
		authed.POST("/auth/password", h.ChangePassword)
		authed.GET("/permissions", middleware.RequirePerm(auth.PermPageUsers, auth.PermPageRoles), h.ListPermissions)

		authed.PUT("/brand", h.UpdateBrand)

		authed.GET("/dashboard", middleware.RequirePerm(auth.PermPageAlerts), h.Dashboard)
		authed.GET("/alerts/active", middleware.RequirePerm(auth.PermPageAlerts), h.ActiveAlerts)
		authed.GET("/alerts/history", middleware.RequirePerm(auth.PermPageHistory), h.History)

		authed.GET("/mutes", middleware.RequirePerm(auth.PermPageMutes), h.ListMutes)
		authed.POST("/mutes", middleware.RequirePerm(auth.PermPageMutes), h.CreateMute)
		authed.DELETE("/mutes/:id", middleware.RequirePerm(auth.PermPageMutes), h.DeleteMute)

		authed.GET("/settings/notification", middleware.RequirePerm(auth.PermPageChannels), h.GetNotification)
		authed.PUT("/settings/notification", middleware.RequirePerm(auth.PermPageChannels), h.UpdateNotification)
		authed.POST("/settings/notification/test", middleware.RequirePerm(auth.PermPageChannels), h.TestNotification)

		authed.POST("/aggregator/flush", middleware.RequirePerm(auth.PermAggFlush), h.Flush)

		authed.GET("/datasources", middleware.RequirePerm(auth.PermPageDatasources, auth.PermPageRules, auth.PermPageQuery), h.ListDatasources)
		authed.POST("/datasources", middleware.RequirePerm(auth.PermPageDatasources), h.CreateDatasource)
		authed.POST("/datasources/test", middleware.RequirePerm(auth.PermPageDatasources), h.ProbeDatasource)
		authed.PUT("/datasources/:id", middleware.RequirePerm(auth.PermPageDatasources), h.UpdateDatasource)
		authed.DELETE("/datasources/:id", middleware.RequirePerm(auth.PermPageDatasources), h.DeleteDatasource)
		authed.POST("/datasources/:id/test", middleware.RequirePerm(auth.PermPageDatasources), h.TestDatasource)
		authed.POST("/datasources/:id/sync", middleware.RequirePerm(auth.PermPageDatasources, auth.PermPageTags, auth.PermPageRules), h.SyncDatasourceFromPrometheus)
		authed.GET("/datasources/:id/rules", middleware.RequirePerm(auth.PermPageRules), h.ListPrometheusRules)
		authed.GET("/datasources/:id/metrics", middleware.RequirePerm(auth.PermPageQuery, auth.PermPageRules), h.ListDatasourceMetrics)

		authed.POST("/query", middleware.RequirePerm(auth.PermPageQuery), h.QueryPromQL)

		authed.GET("/alert-rules", middleware.RequirePerm(auth.PermPageRules), h.ListAlertRules)
		authed.POST("/alert-rules", middleware.RequirePerm(auth.PermPageRules), h.CreateAlertRule)
		authed.POST("/alert-rules/batch", middleware.RequirePerm(auth.PermPageRules), h.BatchAlertRules)
		authed.POST("/alert-rules/import", middleware.RequirePerm(auth.PermPageRules), h.ImportPrometheusRules)
		authed.PUT("/alert-rules/:id", middleware.RequirePerm(auth.PermPageRules), h.UpdateAlertRule)
		authed.DELETE("/alert-rules/:id", middleware.RequirePerm(auth.PermPageRules), h.DeleteAlertRule)
		authed.POST("/alert-rules/:id/enabled", middleware.RequirePerm(auth.PermPageRules), h.SetAlertRuleEnabled)

		authed.GET("/groups", middleware.RequirePerm(auth.PermPageGroups, auth.PermPageRules, auth.PermPageChannels, auth.PermPageUsers, auth.PermPageRoles), h.ListGroups)
		authed.POST("/groups", middleware.RequirePerm(auth.PermPageGroups), h.CreateGroup)
		authed.PUT("/groups/:id", middleware.RequirePerm(auth.PermPageGroups), h.UpdateGroup)
		authed.DELETE("/groups/:id", middleware.RequirePerm(auth.PermPageGroups), h.DeleteGroup)
		authed.GET("/groups/:id/channels", middleware.RequirePerm(auth.PermPageChannels, auth.PermPageGroups), h.GetGroupChannels)
		authed.PUT("/groups/:id/channels", middleware.RequirePerm(auth.PermPageChannels, auth.PermPageGroups), h.UpdateGroupChannels)

		authed.GET("/tags", middleware.RequirePerm(auth.PermPageTags, auth.PermPageRules), h.ListTags)
		authed.POST("/tags", middleware.RequirePerm(auth.PermPageTags), h.CreateTag)
		authed.PUT("/tags/:id", middleware.RequirePerm(auth.PermPageTags), h.UpdateTag)
		authed.DELETE("/tags/:id", middleware.RequirePerm(auth.PermPageTags), h.DeleteTag)
		authed.GET("/tag-rules", middleware.RequirePerm(auth.PermPageTags), h.ListTagRules)
		authed.GET("/targets", middleware.RequirePerm(auth.PermPageTags), h.DiscoverTargets)

		authed.GET("/users", middleware.RequirePerm(auth.PermPageUsers), h.ListUsers)
		authed.POST("/users", middleware.RequirePerm(auth.PermPageUsers), h.CreateUser)
		authed.PUT("/users/:id", middleware.RequirePerm(auth.PermPageUsers), h.UpdateUser)
		authed.DELETE("/users/:id", middleware.RequirePerm(auth.PermPageUsers), h.DeleteUser)

		authed.GET("/roles", middleware.RequirePerm(auth.PermPageRoles, auth.PermPageUsers), h.ListRoles)
		authed.POST("/roles", middleware.RequirePerm(auth.PermPageRoles), h.CreateRole)
		authed.PUT("/roles/:id", middleware.RequirePerm(auth.PermPageRoles), h.UpdateRole)
		authed.DELETE("/roles/:id", middleware.RequirePerm(auth.PermPageRoles), h.DeleteRole)
	}

	mountSPA(r, cfg.Server.UIDir)
	return r
}
