package service

import (
	"context"
	"fmt"
	"log"
	"smart-alert-aggregator/internal/model"
	"sort"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"smart-alert-aggregator/internal/auth"
	"smart-alert-aggregator/internal/redisx"
)

// AuthService persists users/roles in SQLite; bearer sessions live in Redis
// (TTL = auth.session_ttl, default 8h).
type AuthService struct {
	db         *gorm.DB
	mu         sync.Mutex
	sessionTTL time.Duration
	sessions   *redisx.SessionStore
}

// NewAuthService seeds built-in roles + the default admin, imports any legacy
// JSON store on first run, and returns the service.
func NewAuthService(db *gorm.DB, sessionTTL time.Duration, legacyPath string, sessions *redisx.SessionStore) (*AuthService, error) {
	if sessionTTL <= 0 {
		sessionTTL = 8 * time.Hour
	}
	if sessions == nil {
		return nil, fmt.Errorf("redis session store is required")
	}
	s := &AuthService{db: db, sessionTTL: sessionTTL, sessions: sessions}
	if err := s.importLegacy(legacyPath); err != nil {
		return nil, err
	}
	if err := s.ensureSeed(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *AuthService) importLegacy(path string) error {
	var count int64
	if err := s.db.Model(&model.User{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	var df struct {
		Users    []model.User    `json:"users"`
		Roles    []model.Role    `json:"roles"`
		Sessions []model.Session `json:"sessions"`
	}
	ok, err := readLegacyJSON(path, &df)
	if err != nil {
		return err
	}
	if !ok || (len(df.Users) == 0 && len(df.Roles) == 0) {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		for i := range df.Roles {
			if err := tx.Create(&df.Roles[i]).Error; err != nil {
				return err
			}
		}
		for i := range df.Users {
			if err := tx.Create(&df.Users[i]).Error; err != nil {
				return err
			}
		}
		now := time.Now()
		for i := range df.Sessions {
			if df.Sessions[i].ExpiresAt.After(now) {
				if err := tx.Create(&df.Sessions[i]).Error; err != nil {
					return err
				}
			}
		}
		log.Printf("auth: imported legacy store %s (%d user(s), %d role(s))", path, len(df.Users), len(df.Roles))
		return nil
	})
}

func (s *AuthService) ensureSeed() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()

	// admin role kept in sync with the full permission catalog.
	if err := s.upsertBuiltinRole(model.Role{
		ID: auth.RoleIDAdmin, Name: "admin", Description: "全部权限",
		Permissions: auth.AllPermissionKeys(), Builtin: true, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return err
	}
	if err := s.upsertBuiltinRole(model.Role{
		ID: auth.RoleIDOperator, Name: "operator", Description: "告警与屏蔽操作",
		Permissions: []string{auth.PermPageAlerts, auth.PermPageMutes, auth.PermPageHistory, auth.PermPageDatasources, auth.PermPageRules, auth.PermPageQuery, auth.PermPageGroups, auth.PermPageTags},
		Builtin:     true, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return err
	}
	// viewer: create only if missing (don't overwrite customizations).
	if _, err := s.getRole(auth.RoleIDViewer); err == gorm.ErrRecordNotFound {
		v := model.Role{
			ID: auth.RoleIDViewer, Name: "viewer", Description: "只读查看",
			Permissions: []string{auth.PermPageAlerts, auth.PermPageHistory, auth.PermPageQuery},
			Builtin:     true, CreatedAt: now, UpdatedAt: now,
		}
		if err := s.db.Create(&v).Error; err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	var users int64
	if err := s.db.Model(&model.User{}).Count(&users).Error; err != nil {
		return err
	}
	if users == 0 {
		hash, err := auth.HashPassword(auth.DefaultAdminPassword)
		if err != nil {
			return err
		}
		u := model.User{
			ID: "user-admin", Username: auth.DefaultAdminUsername, DisplayName: "管理员",
			PasswordHash: hash, RoleIDs: []string{auth.RoleIDAdmin},
			CreatedAt: now, UpdatedAt: now,
		}
		if err := s.db.Create(&u).Error; err != nil {
			return err
		}
		log.Printf("auth: seeded default admin user %q / %q — please change the password", auth.DefaultAdminUsername, auth.DefaultAdminPassword)
	}
	return nil
}

// upsertBuiltinRole creates the role, or syncs its permissions if the desired
// set changed (keeps admin/operator aligned with new permission keys).
func (s *AuthService) upsertBuiltinRole(want model.Role) error {
	existing, err := s.getRole(want.ID)
	if err == gorm.ErrRecordNotFound {
		return s.db.Create(&want).Error
	}
	if err != nil {
		return err
	}
	if !sameStringSet(existing.Permissions, want.Permissions) {
		existing.Permissions = want.Permissions
		existing.UpdatedAt = time.Now()
		return s.db.Save(&existing).Error
	}
	return nil
}

func (s *AuthService) getRole(id string) (model.Role, error) {
	var r model.Role
	err := s.db.First(&r, "id = ?", id).Error
	return r, err
}

func (s *AuthService) allRoles() ([]model.Role, error) {
	var roles []model.Role
	err := s.db.Order("builtin desc, name asc").Find(&roles).Error
	return roles, err
}

func (s *AuthService) getUserByID(id string) (model.User, error) {
	var u model.User
	err := s.db.First(&u, "id = ?", id).Error
	return u, err
}

func (s *AuthService) purgeExpiredSessions(now time.Time) {
	// Sessions live in Redis with TTL; SQLite sessions table is legacy only.
	_ = now
	_ = s.db.Where("expires_at <= ?", time.Now()).Delete(&model.Session{}).Error
}

// Login validates credentials and returns a session token.
func (s *AuthService) Login(username, password string) (token string, user model.PublicUser, perms []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()

	username = strings.TrimSpace(username)
	var u model.User
	if e := s.db.First(&u, "username = ?", username).Error; e != nil {
		return "", model.PublicUser{}, nil, fmt.Errorf("用户名或密码错误")
	}
	if u.Disabled || !auth.CheckPassword(u.PasswordHash, password) {
		return "", model.PublicUser{}, nil, fmt.Errorf("用户名或密码错误")
	}

	if auth.NeedsRehash(u.PasswordHash) {
		if hash, herr := auth.HashPassword(password); herr == nil {
			u.PasswordHash = hash
			u.UpdatedAt = now
			_ = s.db.Model(&model.User{}).Where("id = ?", u.ID).Updates(map[string]interface{}{"password_hash": hash, "updated_at": now}).Error
		}
	}

	tok, err := newToken()
	if err != nil {
		return "", model.PublicUser{}, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.sessions.Create(ctx, tok, u.ID); err != nil {
		return "", model.PublicUser{}, nil, fmt.Errorf("写入会话失败: %w", err)
	}
	p, err := s.permsForUser(u)
	if err != nil {
		return "", model.PublicUser{}, nil, err
	}
	return tok, u.Public(), p, nil
}

func (s *AuthService) Logout(token string) {
	if strings.TrimSpace(token) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s.sessions.Delete(ctx, token)
}

// ResolveSession returns user and permissions for a valid token.
func (s *AuthService) ResolveSession(token string) (model.PublicUser, []string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	sess, err := s.sessions.Get(ctx, token)
	if err != nil {
		return model.PublicUser{}, nil, err
	}
	u, err := s.getUserByID(sess.UserID)
	if err != nil {
		return model.PublicUser{}, nil, fmt.Errorf("用户不存在")
	}
	if u.Disabled {
		return model.PublicUser{}, nil, fmt.Errorf("账号已禁用")
	}
	p, err := s.permsForUser(u)
	if err != nil {
		return model.PublicUser{}, nil, err
	}
	return u.Public(), p, nil
}

// ChangePassword updates the current user's password after verifying the old one.
func (s *AuthService) ChangePassword(userID, oldPassword, newPassword string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.getUserByID(userID)
	if err != nil {
		return fmt.Errorf("用户不存在")
	}
	if u.Disabled {
		return fmt.Errorf("账号已禁用")
	}
	if !auth.CheckPassword(u.PasswordHash, oldPassword) {
		return fmt.Errorf("原密码不正确")
	}
	if oldPassword == newPassword {
		return fmt.Errorf("新密码不能与原密码相同")
	}
	hash, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := s.db.Model(&model.User{}).Where("id = ?", u.ID).
		Updates(map[string]interface{}{"password_hash": hash, "updated_at": time.Now()}).Error; err != nil {
		return err
	}
	// 改密后作废该用户全部 Redis 会话
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s.sessions.DeleteUserSessions(ctx, u.ID)
	return nil
}

func (s *AuthService) permsForUser(u model.User) ([]string, error) {
	roles, err := s.allRoles()
	if err != nil {
		return nil, err
	}
	byID := map[string]model.Role{}
	for _, r := range roles {
		byID[r.ID] = r
	}
	set := map[string]struct{}{}
	for _, rid := range u.RoleIDs {
		if r, ok := byID[rid]; ok {
			for _, p := range r.Permissions {
				set[p] = struct{}{}
			}
		}
	}
	for _, p := range u.ExtraPerms {
		set[p] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

// GroupsForUser returns allowed group IDs. all=true means unrestricted.
func (s *AuthService) GroupsForUser(userID string) (ids []string, all bool) {
	u, err := s.getUserByID(userID)
	if err != nil {
		return nil, false
	}
	roles, err := s.allRoles()
	if err != nil {
		return nil, false
	}
	byID := map[string]model.Role{}
	for _, r := range roles {
		byID[r.ID] = r
	}
	set := map[string]struct{}{}
	hasAny := false
	for _, gid := range u.GroupIDs {
		gid = strings.TrimSpace(gid)
		if gid == "" {
			continue
		}
		hasAny = true
		set[gid] = struct{}{}
	}
	for _, rid := range u.RoleIDs {
		if r, ok := byID[rid]; ok {
			for _, gid := range r.GroupIDs {
				gid = strings.TrimSpace(gid)
				if gid == "" {
					continue
				}
				hasAny = true
				set[gid] = struct{}{}
			}
		}
	}
	if !hasAny {
		return nil, true
	}
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, false
}

// CanAccessGroup reports whether user may use the group.
func (s *AuthService) CanAccessGroup(userID, groupID string) bool {
	ids, all := s.GroupsForUser(userID)
	if all {
		return true
	}
	for _, id := range ids {
		if id == groupID {
			return true
		}
	}
	return false
}

func (s *AuthService) ListUsers() []model.PublicUser {
	var users []model.User
	_ = s.db.Order("created_at asc").Find(&users).Error
	out := make([]model.PublicUser, 0, len(users))
	for _, u := range users {
		out = append(out, u.Public())
	}
	return out
}

func (s *AuthService) ListRoles() []model.Role {
	roles, _ := s.allRoles()
	return roles
}

func (s *AuthService) validateRoleIDs(ids []string) error {
	for _, id := range ids {
		if _, err := s.getRole(id); err != nil {
			return fmt.Errorf("角色不存在: %s", id)
		}
	}
	return nil
}

func (s *AuthService) CreateUser(req auth.CreateUserRequest) (model.PublicUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	username := strings.TrimSpace(req.Username)
	if username == "" {
		return model.PublicUser{}, fmt.Errorf("用户名不能为空")
	}
	var dup int64
	s.db.Model(&model.User{}).Where("username = ?", username).Count(&dup)
	if dup > 0 {
		return model.PublicUser{}, fmt.Errorf("用户名已存在")
	}
	if err := s.validateRoleIDs(req.RoleIDs); err != nil {
		return model.PublicUser{}, err
	}
	perms, err := normalizePerms(req.ExtraPerms)
	if err != nil {
		return model.PublicUser{}, err
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		return model.PublicUser{}, err
	}
	now := time.Now()
	u := model.User{
		ID: newID("user"), Username: username, DisplayName: strings.TrimSpace(req.DisplayName),
		PasswordHash: hash, RoleIDs: uniqueStrings(req.RoleIDs), ExtraPerms: perms,
		GroupIDs:  uniqueStrings(req.GroupIDs),
		CreatedAt: now, UpdatedAt: now,
	}
	if u.DisplayName == "" {
		u.DisplayName = username
	}
	if err := s.db.Create(&u).Error; err != nil {
		return model.PublicUser{}, err
	}
	return u.Public(), nil
}

func (s *AuthService) UpdateUser(id string, req auth.UpdateUserRequest) (model.PublicUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.getUserByID(id)
	if err != nil {
		return model.PublicUser{}, fmt.Errorf("用户不存在")
	}
	if req.DisplayName != nil {
		u.DisplayName = strings.TrimSpace(*req.DisplayName)
	}
	revokeSessions := false
	if req.Password != nil && *req.Password != "" {
		hash, err := auth.HashPassword(*req.Password)
		if err != nil {
			return model.PublicUser{}, err
		}
		u.PasswordHash = hash
		revokeSessions = true
	}
	if req.SetRoles {
		if err := s.validateRoleIDs(req.RoleIDs); err != nil {
			return model.PublicUser{}, err
		}
		u.RoleIDs = uniqueStrings(req.RoleIDs)
	}
	if req.SetPerms {
		perms, err := normalizePerms(req.ExtraPerms)
		if err != nil {
			return model.PublicUser{}, err
		}
		u.ExtraPerms = perms
	}
	if req.SetGroups {
		u.GroupIDs = uniqueStrings(req.GroupIDs)
	}
	if req.Disabled != nil {
		if *req.Disabled && !u.Disabled {
			if s.isLastEnabledAdmin(u.ID) {
				return model.PublicUser{}, fmt.Errorf("不能禁用最后一个管理员")
			}
		}
		if *req.Disabled {
			revokeSessions = true
		}
		u.Disabled = *req.Disabled
	}
	u.UpdatedAt = time.Now()
	if err := s.db.Save(&u).Error; err != nil {
		return model.PublicUser{}, err
	}
	if revokeSessions {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		s.sessions.DeleteUserSessions(ctx, u.ID)
	}
	return u.Public(), nil
}

func (s *AuthService) DeleteUser(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.getUserByID(id)
	if err != nil {
		return fmt.Errorf("用户不存在")
	}
	if s.isLastEnabledAdmin(u.ID) {
		return fmt.Errorf("不能删除最后一个管理员")
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&model.User{}, "id = ?", u.ID).Error; err != nil {
			return err
		}
		_ = tx.Where("user_id = ?", u.ID).Delete(&model.Session{}).Error
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		s.sessions.DeleteUserSessions(ctx, u.ID)
		return nil
	})
}

func (s *AuthService) isLastEnabledAdmin(userID string) bool {
	var users []model.User
	_ = s.db.Find(&users).Error
	count := 0
	for _, u := range users {
		if u.Disabled {
			continue
		}
		perms, _ := s.permsForUser(u)
		has := false
		for _, p := range perms {
			if p == auth.PermPageUsers || p == auth.PermPageRoles {
				has = true
				break
			}
		}
		for _, rid := range u.RoleIDs {
			if rid == auth.RoleIDAdmin {
				has = true
				break
			}
		}
		if has {
			count++
			if u.ID != userID {
				return false
			}
		}
	}
	return count <= 1
}

func (s *AuthService) CreateRole(req auth.CreateRoleRequest) (model.Role, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return model.Role{}, fmt.Errorf("角色名不能为空")
	}
	roles, _ := s.allRoles()
	for _, r := range roles {
		if strings.EqualFold(r.Name, name) {
			return model.Role{}, fmt.Errorf("角色名已存在")
		}
	}
	perms, err := normalizePerms(req.Permissions)
	if err != nil {
		return model.Role{}, err
	}
	now := time.Now()
	r := model.Role{
		ID: newID("role"), Name: name, Description: strings.TrimSpace(req.Description),
		Permissions: perms, GroupIDs: uniqueStrings(req.GroupIDs), Builtin: false,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.db.Create(&r).Error; err != nil {
		return model.Role{}, err
	}
	return r, nil
}

func (s *AuthService) UpdateRole(id string, req auth.UpdateRoleRequest) (model.Role, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.getRole(id)
	if err != nil {
		return model.Role{}, fmt.Errorf("角色不存在")
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return model.Role{}, fmt.Errorf("角色名不能为空")
		}
		roles, _ := s.allRoles()
		for _, other := range roles {
			if other.ID != id && strings.EqualFold(other.Name, name) {
				return model.Role{}, fmt.Errorf("角色名已存在")
			}
		}
		r.Name = name
	}
	if req.Description != nil {
		r.Description = strings.TrimSpace(*req.Description)
	}
	if req.SetPerms {
		perms, err := normalizePerms(req.Permissions)
		if err != nil {
			return model.Role{}, err
		}
		r.Permissions = perms
	}
	if req.SetGroups {
		r.GroupIDs = uniqueStrings(req.GroupIDs)
	}
	r.UpdatedAt = time.Now()
	if err := s.db.Save(&r).Error; err != nil {
		return model.Role{}, err
	}
	return r, nil
}

func (s *AuthService) DeleteRole(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.getRole(id)
	if err != nil {
		return fmt.Errorf("角色不存在")
	}
	if r.Builtin {
		return fmt.Errorf("内置角色不可删除")
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		var users []model.User
		if err := tx.Find(&users).Error; err != nil {
			return err
		}
		for i := range users {
			kept := make([]string, 0, len(users[i].RoleIDs))
			changed := false
			for _, rid := range users[i].RoleIDs {
				if rid == id {
					changed = true
					continue
				}
				kept = append(kept, rid)
			}
			if changed {
				users[i].RoleIDs = kept
				if err := tx.Save(&users[i]).Error; err != nil {
					return err
				}
			}
		}
		return tx.Delete(&model.Role{}, "id = ?", id).Error
	})
}
