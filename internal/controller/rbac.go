package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/auth"
	"smart-alert-aggregator/internal/middleware"
)

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (h *Handler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	token, user, perms, err := h.auth.Login(req.Username, req.Password)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"token":       token,
		"user":        user,
		"permissions": perms,
	})
}

func (h *Handler) Logout(c *gin.Context) {
	h.auth.Logout(middleware.CurrentToken(c))
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

type changePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

func (h *Handler) ChangePassword(c *gin.Context) {
	var req changePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	user, ok := middleware.CurrentUser(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	if err := h.auth.ChangePassword(user.ID, req.OldPassword, req.NewPassword); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (h *Handler) Me(c *gin.Context) {
	user, _ := middleware.CurrentUser(c)
	ids, all := h.auth.GroupsForUser(user.ID)
	c.JSON(http.StatusOK, gin.H{
		"user":        user,
		"permissions": middleware.CurrentPerms(c),
		"group_ids":   ids,
		"all_groups":  all,
	})
}

func (h *Handler) ListPermissions(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"permissions": auth.Catalog()})
}

func (h *Handler) ListUsers(c *gin.Context) {
	users := h.auth.ListUsers()
	c.JSON(http.StatusOK, gin.H{"count": len(users), "users": users})
}

func (h *Handler) CreateUser(c *gin.Context) {
	var req auth.CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	user, err := h.auth.CreateUser(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"user": user})
}

type updateUserBody struct {
	DisplayName *string   `json:"display_name"`
	Password    *string   `json:"password"`
	RoleIDs     *[]string `json:"role_ids"`
	ExtraPerms  *[]string `json:"extra_perms"`
	GroupIDs    *[]string `json:"group_ids"`
	Disabled    *bool     `json:"disabled"`
}

func (h *Handler) UpdateUser(c *gin.Context) {
	var body updateUserBody
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req := auth.UpdateUserRequest{
		DisplayName: body.DisplayName,
		Password:    body.Password,
		Disabled:    body.Disabled,
	}
	if body.RoleIDs != nil {
		req.SetRoles = true
		req.RoleIDs = *body.RoleIDs
	}
	if body.ExtraPerms != nil {
		req.SetPerms = true
		req.ExtraPerms = *body.ExtraPerms
	}
	if body.GroupIDs != nil {
		req.SetGroups = true
		req.GroupIDs = *body.GroupIDs
	}
	user, err := h.auth.UpdateUser(c.Param("id"), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": user})
}

func (h *Handler) DeleteUser(c *gin.Context) {
	if err := h.auth.DeleteUser(c.Param("id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

func (h *Handler) ListRoles(c *gin.Context) {
	roles := h.auth.ListRoles()
	c.JSON(http.StatusOK, gin.H{"count": len(roles), "roles": roles})
}

func (h *Handler) CreateRole(c *gin.Context) {
	var req auth.CreateRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	role, err := h.auth.CreateRole(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"role": role})
}

type updateRoleBody struct {
	Name        *string   `json:"name"`
	Description *string   `json:"description"`
	Permissions *[]string `json:"permissions"`
	GroupIDs    *[]string `json:"group_ids"`
}

func (h *Handler) UpdateRole(c *gin.Context) {
	var body updateRoleBody
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req := auth.UpdateRoleRequest{
		Name:        body.Name,
		Description: body.Description,
	}
	if body.Permissions != nil {
		req.SetPerms = true
		req.Permissions = *body.Permissions
	}
	if body.GroupIDs != nil {
		req.SetGroups = true
		req.GroupIDs = *body.GroupIDs
	}
	role, err := h.auth.UpdateRole(c.Param("id"), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"role": role})
}

func (h *Handler) DeleteRole(c *gin.Context) {
	if err := h.auth.DeleteRole(c.Param("id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}
