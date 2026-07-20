package auth

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Store persists users, roles and sessions.
type Store struct {
	mu         sync.RWMutex
	path       string
	sessionTTL time.Duration
	users      []User
	roles      []Role
	sessions   []Session
}

func NewStore(path string, sessionTTL time.Duration) (*Store, error) {
	if path == "" {
		path = "data/auth.json"
	}
	if sessionTTL <= 0 {
		sessionTTL = 168 * time.Hour
	}
	s := &Store{
		path:       path,
		sessionTTL: sessionTTL,
		users:      make([]User, 0),
		roles:      make([]Role, 0),
		sessions:   make([]Session, 0),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	if err := s.ensureSeedLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) Path() string { return s.path }

func (s *Store) load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read auth store: %w", err)
	}
	if len(data) == 0 {
		return nil
	}
	var df dataFile
	if err := json.Unmarshal(data, &df); err != nil {
		return fmt.Errorf("parse auth store: %w", err)
	}
	s.users = df.Users
	s.roles = df.Roles
	s.sessions = df.Sessions
	s.purgeSessionsLocked(time.Now())
	return nil
}

func (s *Store) saveLocked() error {
	dir := filepath.Dir(s.path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("mkdir auth store: %w", err)
		}
	}
	df := dataFile{Users: s.users, Roles: s.roles, Sessions: s.sessions}
	data, err := json.MarshalIndent(df, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		if werr := os.WriteFile(s.path, data, 0o644); werr != nil {
			return fmt.Errorf("write auth store: %w", err)
		}
		return nil
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		if werr := os.WriteFile(s.path, data, 0o644); werr != nil {
			return fmt.Errorf("write auth store: %w", werr)
		}
	}
	return nil
}

func (s *Store) ensureSeedLocked() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	changed := false

	if !s.hasRoleLocked(RoleIDAdmin) {
		s.roles = append(s.roles, Role{
			ID: RoleIDAdmin, Name: "admin", Description: "全部权限",
			Permissions: AllPermissionKeys(), Builtin: true, CreatedAt: now, UpdatedAt: now,
		})
		changed = true
	} else {
		// keep admin role in sync with new permission keys
		for i := range s.roles {
			if s.roles[i].ID != RoleIDAdmin {
				continue
			}
			all := AllPermissionKeys()
			if !sameStringSet(s.roles[i].Permissions, all) {
				s.roles[i].Permissions = all
				s.roles[i].UpdatedAt = now
				changed = true
			}
		}
	}
	if !s.hasRoleLocked(RoleIDOperator) {
		s.roles = append(s.roles, Role{
			ID: RoleIDOperator, Name: "operator", Description: "告警与屏蔽操作",
			Permissions: []string{PermPageAlerts, PermPageMutes, PermPageHistory, PermPageDatasources, PermPageRules, PermPageQuery, PermPageGroups},
			Builtin: true, CreatedAt: now, UpdatedAt: now,
		})
		changed = true
	} else {
		for i := range s.roles {
			if s.roles[i].ID != RoleIDOperator {
				continue
			}
			want := []string{PermPageAlerts, PermPageMutes, PermPageHistory, PermPageDatasources, PermPageRules, PermPageQuery, PermPageGroups}
			if !sameStringSet(s.roles[i].Permissions, want) {
				// only add missing keys, don't remove custom additions if any — keep builtin sync exact
				s.roles[i].Permissions = want
				s.roles[i].UpdatedAt = now
				changed = true
			}
		}
	}
	if !s.hasRoleLocked(RoleIDViewer) {
		s.roles = append(s.roles, Role{
			ID: RoleIDViewer, Name: "viewer", Description: "只读查看",
			Permissions: []string{PermPageAlerts, PermPageHistory, PermPageQuery},
			Builtin: true, CreatedAt: now, UpdatedAt: now,
		})
		changed = true
	}

	if len(s.users) == 0 {
		hash, err := HashPassword(DefaultAdminPassword)
		if err != nil {
			return err
		}
		s.users = append(s.users, User{
			ID: "user-admin", Username: DefaultAdminUsername, DisplayName: "管理员",
			PasswordHash: hash, RoleIDs: []string{RoleIDAdmin},
			CreatedAt: now, UpdatedAt: now,
		})
		changed = true
		log.Printf("auth: seeded default admin user %q / %q — please change the password", DefaultAdminUsername, DefaultAdminPassword)
	}

	if changed {
		return s.saveLocked()
	}
	return nil
}

func (s *Store) hasRoleLocked(id string) bool {
	for _, r := range s.roles {
		if r.ID == id {
			return true
		}
	}
	return false
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s-%d-%s", prefix, time.Now().UnixNano(), hex.EncodeToString(b[:]))
}

func newToken() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (s *Store) purgeSessionsLocked(now time.Time) {
	kept := s.sessions[:0]
	for _, sess := range s.sessions {
		if sess.ExpiresAt.After(now) {
			kept = append(kept, sess)
		}
	}
	s.sessions = kept
}

// Login validates credentials and returns a session token.
func (s *Store) Login(username, password string) (token string, user PublicUser, perms []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.purgeSessionsLocked(now)

	username = strings.TrimSpace(username)
	var u *User
	for i := range s.users {
		if s.users[i].Username == username {
			u = &s.users[i]
			break
		}
	}
	if u == nil || u.Disabled || !CheckPassword(u.PasswordHash, password) {
		return "", PublicUser{}, nil, fmt.Errorf("用户名或密码错误")
	}

	// upgrade legacy bcrypt hashes to salted MD5 on successful login
	if NeedsRehash(u.PasswordHash) {
		if hash, err := HashPassword(password); err == nil {
			u.PasswordHash = hash
			u.UpdatedAt = now
		}
	}

	tok, err := newToken()
	if err != nil {
		return "", PublicUser{}, nil, err
	}
	s.sessions = append(s.sessions, Session{
		Token: tok, UserID: u.ID, ExpiresAt: now.Add(s.sessionTTL), CreatedAt: now,
	})
	if err := s.saveLocked(); err != nil {
		return "", PublicUser{}, nil, err
	}
	return tok, u.Public(), s.permsForUserLocked(*u), nil
}

func (s *Store) Logout(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.sessions[:0]
	for _, sess := range s.sessions {
		if sess.Token != token {
			kept = append(kept, sess)
		}
	}
	s.sessions = kept
	_ = s.saveLocked()
}

// ChangePassword updates the current user's password after verifying the old one.
func (s *Store) ChangePassword(userID, oldPassword, newPassword string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.users {
		if s.users[i].ID == userID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("用户不存在")
	}
	u := s.users[idx]
	if u.Disabled {
		return fmt.Errorf("账号已禁用")
	}
	if !CheckPassword(u.PasswordHash, oldPassword) {
		return fmt.Errorf("原密码不正确")
	}
	if oldPassword == newPassword {
		return fmt.Errorf("新密码不能与原密码相同")
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	u.PasswordHash = hash
	u.UpdatedAt = time.Now()
	s.users[idx] = u
	return s.saveLocked()
}

// ResolveSession returns user and permissions for a valid token.
func (s *Store) ResolveSession(token string) (PublicUser, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.purgeSessionsLocked(now)

	var userID string
	found := false
	for _, sess := range s.sessions {
		if sess.Token == token {
			userID = sess.UserID
			found = true
			break
		}
	}
	if !found {
		return PublicUser{}, nil, fmt.Errorf("未登录或会话已过期")
	}
	for _, u := range s.users {
		if u.ID == userID {
			if u.Disabled {
				return PublicUser{}, nil, fmt.Errorf("账号已禁用")
			}
			return u.Public(), s.permsForUserLocked(u), nil
		}
	}
	return PublicUser{}, nil, fmt.Errorf("用户不存在")
}

func (s *Store) permsForUserLocked(u User) []string {
	set := map[string]struct{}{}
	for _, rid := range u.RoleIDs {
		for _, r := range s.roles {
			if r.ID != rid {
				continue
			}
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
	return out
}

// GroupsForUser returns allowed group IDs. all=true means unrestricted.
func (s *Store) GroupsForUser(userID string) (ids []string, all bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var u *User
	for i := range s.users {
		if s.users[i].ID == userID {
			u = &s.users[i]
			break
		}
	}
	if u == nil {
		return nil, false
	}
	return s.groupsForUserLocked(*u)
}

func (s *Store) groupsForUserLocked(u User) (ids []string, all bool) {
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
		for _, r := range s.roles {
			if r.ID != rid {
				continue
			}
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
func (s *Store) CanAccessGroup(userID, groupID string) bool {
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

func (s *Store) ListUsers() []PublicUser {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]PublicUser, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, u.Public())
	}
	return out
}

func (s *Store) ListRoles() []Role {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Role, len(s.roles))
	copy(out, s.roles)
	return out
}

type CreateUserRequest struct {
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Password    string   `json:"password"`
	RoleIDs     []string `json:"role_ids"`
	ExtraPerms  []string `json:"extra_perms"`
	GroupIDs    []string `json:"group_ids"`
}

func (s *Store) CreateUser(req CreateUserRequest) (PublicUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	username := strings.TrimSpace(req.Username)
	if username == "" {
		return PublicUser{}, fmt.Errorf("用户名不能为空")
	}
	for _, u := range s.users {
		if u.Username == username {
			return PublicUser{}, fmt.Errorf("用户名已存在")
		}
	}
	if err := s.validateRoleIDsLocked(req.RoleIDs); err != nil {
		return PublicUser{}, err
	}
	perms, err := normalizePerms(req.ExtraPerms)
	if err != nil {
		return PublicUser{}, err
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		return PublicUser{}, err
	}
	now := time.Now()
	u := User{
		ID: newID("user"), Username: username, DisplayName: strings.TrimSpace(req.DisplayName),
		PasswordHash: hash, RoleIDs: uniqueStrings(req.RoleIDs), ExtraPerms: perms,
		GroupIDs: uniqueStrings(req.GroupIDs),
		CreatedAt: now, UpdatedAt: now,
	}
	if u.DisplayName == "" {
		u.DisplayName = username
	}
	s.users = append(s.users, u)
	if err := s.saveLocked(); err != nil {
		s.users = s.users[:len(s.users)-1]
		return PublicUser{}, err
	}
	return u.Public(), nil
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

func (s *Store) UpdateUser(id string, req UpdateUserRequest) (PublicUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.users {
		if s.users[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return PublicUser{}, fmt.Errorf("用户不存在")
	}
	u := s.users[idx]
	if req.DisplayName != nil {
		u.DisplayName = strings.TrimSpace(*req.DisplayName)
	}
	if req.Password != nil && *req.Password != "" {
		hash, err := HashPassword(*req.Password)
		if err != nil {
			return PublicUser{}, err
		}
		u.PasswordHash = hash
	}
	if req.SetRoles {
		if err := s.validateRoleIDsLocked(req.RoleIDs); err != nil {
			return PublicUser{}, err
		}
		u.RoleIDs = uniqueStrings(req.RoleIDs)
	}
	if req.SetPerms {
		perms, err := normalizePerms(req.ExtraPerms)
		if err != nil {
			return PublicUser{}, err
		}
		u.ExtraPerms = perms
	}
	if req.SetGroups {
		u.GroupIDs = uniqueStrings(req.GroupIDs)
	}
	if req.Disabled != nil {
		// prevent disabling the last enabled admin
		if *req.Disabled && !u.Disabled {
			if s.isLastEnabledAdminLocked(u.ID) {
				return PublicUser{}, fmt.Errorf("不能禁用最后一个管理员")
			}
		}
		u.Disabled = *req.Disabled
	}
	u.UpdatedAt = time.Now()
	s.users[idx] = u
	if err := s.saveLocked(); err != nil {
		return PublicUser{}, err
	}
	return u.Public(), nil
}

func (s *Store) DeleteUser(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.users {
		if s.users[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("用户不存在")
	}
	if s.isLastEnabledAdminLocked(id) {
		return fmt.Errorf("不能删除最后一个管理员")
	}
	uid := s.users[idx].ID
	s.users = append(s.users[:idx], s.users[idx+1:]...)
	kept := s.sessions[:0]
	for _, sess := range s.sessions {
		if sess.UserID != uid {
			kept = append(kept, sess)
		}
	}
	s.sessions = kept
	return s.saveLocked()
}

func (s *Store) isLastEnabledAdminLocked(userID string) bool {
	count := 0
	for _, u := range s.users {
		if u.Disabled {
			continue
		}
		perms := s.permsForUserLocked(u)
		has := false
		for _, p := range perms {
			if p == PermPageUsers || p == PermPageRoles {
				has = true
				break
			}
		}
		// treat users with admin role as admins
		for _, rid := range u.RoleIDs {
			if rid == RoleIDAdmin {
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

type CreateRoleRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	GroupIDs    []string `json:"group_ids"`
}

func (s *Store) CreateRole(req CreateRoleRequest) (Role, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return Role{}, fmt.Errorf("角色名不能为空")
	}
	for _, r := range s.roles {
		if strings.EqualFold(r.Name, name) {
			return Role{}, fmt.Errorf("角色名已存在")
		}
	}
	perms, err := normalizePerms(req.Permissions)
	if err != nil {
		return Role{}, err
	}
	now := time.Now()
	r := Role{
		ID: newID("role"), Name: name, Description: strings.TrimSpace(req.Description),
		Permissions: perms, GroupIDs: uniqueStrings(req.GroupIDs), Builtin: false,
		CreatedAt: now, UpdatedAt: now,
	}
	s.roles = append(s.roles, r)
	if err := s.saveLocked(); err != nil {
		s.roles = s.roles[:len(s.roles)-1]
		return Role{}, err
	}
	return r, nil
}

type UpdateRoleRequest struct {
	Name        *string  `json:"name"`
	Description *string  `json:"description"`
	Permissions []string `json:"permissions"`
	GroupIDs    []string `json:"group_ids"`
	SetPerms    bool     `json:"-"`
	SetGroups   bool     `json:"-"`
}

func (s *Store) UpdateRole(id string, req UpdateRoleRequest) (Role, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.roles {
		if s.roles[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Role{}, fmt.Errorf("角色不存在")
	}
	r := s.roles[idx]
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return Role{}, fmt.Errorf("角色名不能为空")
		}
		for _, other := range s.roles {
			if other.ID != id && strings.EqualFold(other.Name, name) {
				return Role{}, fmt.Errorf("角色名已存在")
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
			return Role{}, err
		}
		r.Permissions = perms
	}
	if req.SetGroups {
		r.GroupIDs = uniqueStrings(req.GroupIDs)
	}
	r.UpdatedAt = time.Now()
	s.roles[idx] = r
	if err := s.saveLocked(); err != nil {
		return Role{}, err
	}
	return r, nil
}

func (s *Store) DeleteRole(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.roles {
		if s.roles[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("角色不存在")
	}
	if s.roles[idx].Builtin {
		return fmt.Errorf("内置角色不可删除")
	}
	for i := range s.users {
		kept := s.users[i].RoleIDs[:0]
		for _, rid := range s.users[i].RoleIDs {
			if rid != id {
				kept = append(kept, rid)
			}
		}
		s.users[i].RoleIDs = kept
	}
	s.roles = append(s.roles[:idx], s.roles[idx+1:]...)
	return s.saveLocked()
}

func (s *Store) validateRoleIDsLocked(ids []string) error {
	for _, id := range ids {
		if !s.hasRoleLocked(id) {
			return fmt.Errorf("角色不存在: %s", id)
		}
	}
	return nil
}

func normalizePerms(keys []string) ([]string, error) {
	out := make([]string, 0, len(keys))
	seen := map[string]struct{}{}
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if !IsKnownPermission(k) {
			return nil, fmt.Errorf("未知权限: %s", k)
		}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	sort.Strings(out)
	return out, nil
}

func uniqueStrings(in []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := map[string]struct{}{}
	for _, x := range a {
		set[x] = struct{}{}
	}
	for _, x := range b {
		if _, ok := set[x]; !ok {
			return false
		}
	}
	return true
}

func HasPerm(perms []string, need string) bool {
	for _, p := range perms {
		if p == need {
			return true
		}
	}
	return false
}
