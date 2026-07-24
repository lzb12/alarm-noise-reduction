// Package auth holds permission catalog, password helpers, and request DTOs.
// GORM entities live in internal/model.
package auth

const (
	PermPageAlerts      = "page.alerts"
	PermPageMutes       = "page.mutes"
	PermPageChannels    = "page.channels"
	PermPageHistory     = "page.history"
	PermPageDatasources = "page.datasources"
	PermPageRules       = "page.rules"
	PermPageQuery       = "page.query"
	PermPageGroups      = "page.groups"
	PermPageTags        = "page.tags"
	PermPageUsers       = "page.users"
	PermPageRoles       = "page.roles"
	PermAggFlush        = "aggregator.flush"

	RoleIDAdmin    = "role-admin"
	RoleIDOperator = "role-operator"
	RoleIDViewer   = "role-viewer"

	DefaultAdminUsername = "admin"
	DefaultAdminPassword = "admin123"
)

// PermissionDef is a catalog entry for UI checkboxes.
type PermissionDef struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

func Catalog() []PermissionDef {
	return []PermissionDef{
		{Key: PermPageAlerts, Label: "活跃告警", Description: "查看活跃告警与仪表盘"},
		{Key: PermPageMutes, Label: "屏蔽规则", Description: "查看、创建与解除屏蔽"},
		{Key: PermPageChannels, Label: "通知方式", Description: "查看与保存通知通道配置"},
		{Key: PermPageHistory, Label: "通知历史", Description: "查看通知与处理历史"},
		{Key: PermPageDatasources, Label: "数据源", Description: "添加与管理 Prometheus 数据源"},
		{Key: PermPageRules, Label: "告警规则", Description: "自建 PromQL 规则，或从 Prometheus 导入"},
		{Key: PermPageQuery, Label: "即时查询", Description: "对 Prometheus 执行自定义 PromQL 并查看结果"},
		{Key: PermPageGroups, Label: "业务分组", Description: "创建分组，管理分组通知通道"},
		{Key: PermPageTags, Label: "标签分组", Description: "新建标签并勾选主机/域名，支持随时编辑"},
		{Key: PermPageUsers, Label: "用户管理", Description: "创建用户、分配角色与直授权限"},
		{Key: PermPageRoles, Label: "角色管理", Description: "创建角色并勾选页面权限"},
		{Key: PermAggFlush, Label: "强制刷新", Description: "立刻刷出缓冲中的告警"},
	}
}

func AllPermissionKeys() []string {
	out := make([]string, 0, 8)
	for _, p := range Catalog() {
		out = append(out, p.Key)
	}
	return out
}

func IsKnownPermission(key string) bool {
	for _, p := range Catalog() {
		if p.Key == key {
			return true
		}
	}
	return false
}

// CreateUserRequest / UpdateUserRequest / CreateRoleRequest / UpdateRoleRequest
// are service-layer payloads (controllers bind JSON into these).
type CreateUserRequest struct {
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Password    string   `json:"password"`
	RoleIDs     []string `json:"role_ids"`
	ExtraPerms  []string `json:"extra_perms"`
	GroupIDs    []string `json:"group_ids"`
}

type UpdateUserRequest struct {
	DisplayName *string  `json:"display_name"`
	Password    *string  `json:"password"`
	RoleIDs     []string `json:"role_ids"`
	ExtraPerms  []string `json:"extra_perms"`
	GroupIDs    []string `json:"group_ids"`
	Disabled    *bool    `json:"disabled"`
	SetRoles    bool     `json:"-"`
	SetPerms    bool     `json:"-"`
	SetGroups   bool     `json:"-"`
}

type CreateRoleRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	GroupIDs    []string `json:"group_ids"`
}

type UpdateRoleRequest struct {
	Name        *string  `json:"name"`
	Description *string  `json:"description"`
	Permissions []string `json:"permissions"`
	GroupIDs    []string `json:"group_ids"`
	SetPerms    bool     `json:"-"`
	SetGroups   bool     `json:"-"`
}
