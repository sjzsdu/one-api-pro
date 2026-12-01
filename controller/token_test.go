// token_test.go 覆盖管理员代发令牌接口（POST /api/token/user）的行为与权限边界。
// Covers the admin token-minting endpoint (POST /api/token/user): behavior and privilege boundaries.
//
// 版本: v0.0.29
// 日期: 2026-11-30
// 作者: opencode
package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/modelbus/one-api-pro/common/ctxkey"
	"github.com/modelbus/one-api-pro/model"
)

// mintResponse 复刻 gin.H 信封 + tokenDTO 的响应结构。
// Mirrors the gin.H envelope plus the token DTO shape.
type mintResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    struct {
		Id          int     `json:"id"`
		UserId      int     `json:"user_id"`
		Key         string  `json:"key"`
		Name        string  `json:"name"`
		Status      int     `json:"status"`
		RemainQuota float64 `json:"remain_quota"`
		UsedQuota   float64 `json:"used_quota"`
	} `json:"data"`
}

// runMintHandler 以调用者身份（role）驱动 CreateUserToken，并解析响应。
// Drives CreateUserToken as the given caller role and decodes the response.
func runMintHandler(t *testing.T, callerRole int, body string) mintResponse {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/token/user", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(ctxkey.Role, callerRole)
	CreateUserToken(c)

	if w.Code != http.StatusOK {
		t.Fatalf("handler status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp mintResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, w.Body.String())
	}
	return resp
}

// ensureTokenTable 建令牌表（controller 包的 TestMain 只迁移了用户相关表）。
// Ensure the token table exists (the package TestMain only migrates user-related tables).
func ensureTokenTable(t *testing.T) {
	t.Helper()
	if err := model.DB.AutoMigrate(&model.Token{}); err != nil {
		t.Fatalf("migrate token table: %v", err)
	}
}

// seedCleanUser 建用户并在用例结束后删除。
// controller 包的 TestMain 只建一次内存库、同包用例共享，若用例留下脏数据，
// 会让既有的「用户总数」断言（如 TestGetAllUsers_OmitsAccessToken）失败。
func seedCleanUser(t *testing.T, username string, role int, accessToken string) *model.User {
	t.Helper()
	u := seedUser(t, username, role, accessToken)
	t.Cleanup(func() {
		model.DB.Where("user_id = ?", u.Id).Delete(&model.Token{})
		model.DB.Where("username = ?", username).Delete(&model.User{})
	})
	return u
}

// TestCreateUserToken_MintsTokenForTargetUser 校验代发成功的落库结果：
// 令牌归属目标用户、额度由「元」换算为微元、状态启用、已用额度为 0。
func TestCreateUserToken_MintsTokenForTargetUser(t *testing.T) {
	ensureTokenTable(t)
	target := seedCleanUser(t, "mint-target", model.RoleCommonUser, "mint-target-token")

	resp := runMintHandler(t, model.RoleAdminUser, `{"user_id":`+itoa(target.Id)+`,"name":"app_user","remain_quota":12.5}`)
	if !resp.Success {
		t.Fatalf("success = false, message = %q", resp.Message)
	}
	if resp.Data.UserId != target.Id {
		t.Fatalf("user_id = %d, want %d", resp.Data.UserId, target.Id)
	}
	if resp.Data.Key == "" {
		t.Fatal("返回的 sk 密钥为空")
	}
	if resp.Data.RemainQuota != 12.5 {
		t.Fatalf("remain_quota = %v, want 12.5（元）", resp.Data.RemainQuota)
	}

	var stored model.Token
	if err := model.DB.First(&stored, "id = ?", resp.Data.Id).Error; err != nil {
		t.Fatalf("load minted token: %v", err)
	}
	if stored.UserId != target.Id {
		t.Fatalf("stored user_id = %d, want %d", stored.UserId, target.Id)
	}
	if stored.RemainQuota != 12_500_000 {
		t.Fatalf("stored remain_quota = %d, want 12500000（微元）", stored.RemainQuota)
	}
	if stored.Status != model.TokenStatusEnabled {
		t.Fatalf("stored status = %d, want %d", stored.Status, model.TokenStatusEnabled)
	}
	if stored.UsedQuota != 0 {
		t.Fatalf("stored used_quota = %d, want 0", stored.UsedQuota)
	}
}

// TestCreateUserToken_RejectsHigherOrEqualRole 校验权限边界：
// admin 不能为同级 admin 或 root 发令牌，否则就是越权。
func TestCreateUserToken_RejectsHigherOrEqualRole(t *testing.T) {
	ensureTokenTable(t)
	sameLevel := seedCleanUser(t, "mint-same", model.RoleAdminUser, "mint-same-token")
	root := seedCleanUser(t, "mint-root", model.RoleRootUser, "mint-root-token")

	for _, uid := range []int{sameLevel.Id, root.Id} {
		resp := runMintHandler(t, model.RoleAdminUser, `{"user_id":`+itoa(uid)+`,"name":"nope"}`)
		if resp.Success {
			t.Fatalf("user_id = %d：期望拒绝，实际成功", uid)
		}
	}
}

// TestCreateUserToken_RootCanMintForAdmin 校验边界是「按角色比较」而非「admin 一律不行」：
// root 可以为 admin 发令牌。
func TestCreateUserToken_RootCanMintForAdmin(t *testing.T) {
	ensureTokenTable(t)
	admin := seedCleanUser(t, "mint-admin", model.RoleAdminUser, "mint-admin-token")

	resp := runMintHandler(t, model.RoleRootUser, `{"user_id":`+itoa(admin.Id)+`,"name":"from-root"}`)
	if !resp.Success {
		t.Fatalf("success = false, message = %q", resp.Message)
	}
	if resp.Data.UserId != admin.Id {
		t.Fatalf("user_id = %d, want %d", resp.Data.UserId, admin.Id)
	}
}

// TestCreateUserToken_RejectsUnknownOrDisabledUser 校验目标用户必须存在且处于启用状态。
func TestCreateUserToken_RejectsUnknownOrDisabledUser(t *testing.T) {
	ensureTokenTable(t)
	disabled := seedCleanUser(t, "mint-disabled", model.RoleCommonUser, "mint-disabled-token")
	if err := model.DB.Model(&model.User{}).Where("id = ?", disabled.Id).
		Update("status", model.UserStatusDisabled).Error; err != nil {
		t.Fatalf("disable user: %v", err)
	}

	resp := runMintHandler(t, model.RoleAdminUser, `{"user_id":999999,"name":"ghost"}`)
	if resp.Success {
		t.Fatal("目标用户不存在时应拒绝")
	}
	resp = runMintHandler(t, model.RoleAdminUser, `{"user_id":`+itoa(disabled.Id)+`,"name":"disabled"}`)
	if resp.Success {
		t.Fatal("目标用户被禁用时应拒绝")
	}
}

// TestCreateUserToken_IgnoresCallerSuppliedStatusAndUsedQuota 校验调用方不能借 body
// 伪造令牌状态或已用额度：代发令牌一律建成「启用 + 已用 0」。
func TestCreateUserToken_IgnoresCallerSuppliedStatusAndUsedQuota(t *testing.T) {
	ensureTokenTable(t)
	target := seedCleanUser(t, "mint-forge", model.RoleCommonUser, "mint-forge-token")

	resp := runMintHandler(t, model.RoleAdminUser,
		`{"user_id":`+itoa(target.Id)+`,"name":"forged","status":4,"used_quota":999}`)
	if !resp.Success {
		t.Fatalf("success = false, message = %q", resp.Message)
	}
	if resp.Data.Status != model.TokenStatusEnabled {
		t.Fatalf("status = %d, want %d", resp.Data.Status, model.TokenStatusEnabled)
	}
	if resp.Data.UsedQuota != 0 {
		t.Fatalf("used_quota = %v, want 0", resp.Data.UsedQuota)
	}
}

// TestCreateUserToken_RejectsEmptyName 校验令牌名必填，避免代发出一堆无名令牌。
func TestCreateUserToken_RejectsEmptyName(t *testing.T) {
	ensureTokenTable(t)
	target := seedCleanUser(t, "mint-noname", model.RoleCommonUser, "mint-noname-token")

	resp := runMintHandler(t, model.RoleAdminUser, `{"user_id":`+itoa(target.Id)+`,"name":""}`)
	if resp.Success {
		t.Fatal("令牌名为空时应拒绝")
	}
}

// runUpdateHandler 以调用者身份（role）驱动 UpdateUserToken，并解析响应。
// Drives UpdateUserToken as the given caller role and decodes the response.
func runUpdateHandler(t *testing.T, callerRole int, body string) mintResponse {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/token/user", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(ctxkey.Role, callerRole)
	UpdateUserToken(c)

	if w.Code != http.StatusOK {
		t.Fatalf("handler status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp mintResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, w.Body.String())
	}
	return resp
}

// runDeleteHandler 以调用者身份（role）驱动 DeleteUserToken。
// Drives DeleteUserToken as the given caller role.
func runDeleteHandler(t *testing.T, callerRole int, tokenId int) mintResponse {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/token/user/"+itoa(tokenId), nil)
	c.Set(ctxkey.Role, callerRole)
	c.Params = gin.Params{{Key: "id", Value: itoa(tokenId)}}
	DeleteUserToken(c)

	if w.Code != http.StatusOK {
		t.Fatalf("handler status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp mintResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, w.Body.String())
	}
	return resp
}

// seedOwnedToken 建一个属于 target 用户的令牌，并在用例结束后清理。
// Creates a token owned by the target user and cleans it up afterwards.
func seedOwnedToken(t *testing.T, target *model.User, key string, status int, remainQuota int64) *model.Token {
	t.Helper()
	ensureTokenTable(t)
	tok := &model.Token{
		UserId:      target.Id,
		Key:         key,
		Name:        "owned",
		Status:      status,
		RemainQuota: remainQuota,
		ExpiredTime: -1,
	}
	if err := model.DB.Create(tok).Error; err != nil {
		t.Fatalf("create token: %v", err)
	}
	t.Cleanup(func() {
		model.DB.Where("id = ?", tok.Id).Delete(&model.Token{})
	})
	return tok
}

// TestUpdateUserToken_AdminAdjustsQuota 校验管理员能给别人的令牌加额度，
// 且额度按「元」入参换算为微元落库。
func TestUpdateUserToken_AdminAdjustsQuota(t *testing.T) {
	target := seedCleanUser(t, "upd-target", model.RoleCommonUser, "upd-target-token")
	tok := seedOwnedToken(t, target, "updquota0000000000000000000000000000000000000000", model.TokenStatusEnabled, 1_000_000)

	resp := runUpdateHandler(t, model.RoleAdminUser,
		`{"id":`+itoa(tok.Id)+`,"name":"updated","remain_quota":25,"expired_time":-1}`)
	if !resp.Success {
		t.Fatalf("success = false, message = %q", resp.Message)
	}
	if resp.Data.RemainQuota != 25 {
		t.Fatalf("remain_quota = %v, want 25（元）", resp.Data.RemainQuota)
	}

	var stored model.Token
	if err := model.DB.First(&stored, "id = ?", tok.Id).Error; err != nil {
		t.Fatalf("load token: %v", err)
	}
	if stored.RemainQuota != 25_000_000 {
		t.Fatalf("stored remain_quota = %d, want 25000000（微元）", stored.RemainQuota)
	}
	if stored.Name != "updated" {
		t.Fatalf("stored name = %q, want %q", stored.Name, "updated")
	}
}

// TestUpdateUserToken_TopUpAndEnableInOneCall 校验「加额度 + 恢复启用」一次调用即可完成：
// 令牌额度耗尽（status=exhausted）后，管理员一次 PUT 就能加额度并启用。
// 这是管理员接口与自助接口的关键差异（自助接口校验的是改动前的额度，必须分两步）。
func TestUpdateUserToken_TopUpAndEnableInOneCall(t *testing.T) {
	target := seedCleanUser(t, "upd-exhausted", model.RoleCommonUser, "upd-exhausted-token")
	tok := seedOwnedToken(t, target, "updexhausted000000000000000000000000000000000000", model.TokenStatusExhausted, 0)

	resp := runUpdateHandler(t, model.RoleAdminUser,
		`{"id":`+itoa(tok.Id)+`,"name":"owned","remain_quota":8,"expired_time":-1,"status":1}`)
	if !resp.Success {
		t.Fatalf("success = false, message = %q", resp.Message)
	}

	var stored model.Token
	if err := model.DB.First(&stored, "id = ?", tok.Id).Error; err != nil {
		t.Fatalf("load token: %v", err)
	}
	if stored.Status != model.TokenStatusEnabled {
		t.Fatalf("stored status = %d, want %d", stored.Status, model.TokenStatusEnabled)
	}
	if stored.RemainQuota != 8_000_000 {
		t.Fatalf("stored remain_quota = %d, want 8000000", stored.RemainQuota)
	}
}

// TestUpdateUserToken_ZeroQuotaCannotEnable 校验额度为 0 时不允许启用（风控场景）。
func TestUpdateUserToken_ZeroQuotaCannotEnable(t *testing.T) {
	target := seedCleanUser(t, "upd-zero", model.RoleCommonUser, "upd-zero-token")
	tok := seedOwnedToken(t, target, "updzero00000000000000000000000000000000000000000", model.TokenStatusExhausted, 0)

	resp := runUpdateHandler(t, model.RoleAdminUser,
		`{"id":`+itoa(tok.Id)+`,"name":"owned","remain_quota":0,"expired_time":-1,"status":1}`)
	if resp.Success {
		t.Fatal("额度为 0 时不应允许启用")
	}
}

// TestUpdateUserToken_OmitsStatusKeepsStatus 校验不传 status 时状态保持不变
// （管理员只想加额度、不想动启停状态）。
func TestUpdateUserToken_OmitsStatusKeepsStatus(t *testing.T) {
	target := seedCleanUser(t, "upd-keep", model.RoleCommonUser, "upd-keep-token")
	tok := seedOwnedToken(t, target, "updkeep0000000000000000000000000000000000000000", model.TokenStatusDisabled, 1_000_000)

	resp := runUpdateHandler(t, model.RoleAdminUser,
		`{"id":`+itoa(tok.Id)+`,"name":"owned","remain_quota":9,"expired_time":-1}`)
	if !resp.Success {
		t.Fatalf("success = false, message = %q", resp.Message)
	}

	var stored model.Token
	if err := model.DB.First(&stored, "id = ?", tok.Id).Error; err != nil {
		t.Fatalf("load token: %v", err)
	}
	if stored.Status != model.TokenStatusDisabled {
		t.Fatalf("stored status = %d, want %d（不应被改动）", stored.Status, model.TokenStatusDisabled)
	}
}

// TestUpdateUserToken_RejectsHigherRoleOwner 校验权限边界：
// admin 不能改 root 或同级 admin 名下的令牌。
func TestUpdateUserToken_RejectsHigherRoleOwner(t *testing.T) {
	root := seedCleanUser(t, "upd-root", model.RoleRootUser, "upd-root-token")
	sameLevel := seedCleanUser(t, "upd-same", model.RoleAdminUser, "upd-same-token")

	for _, owner := range []*model.User{root, sameLevel} {
		tok := seedOwnedToken(t, owner, "updguard"+itoa(owner.Id)+"0000000000000000000000000000000", model.TokenStatusEnabled, 1_000_000)
		resp := runUpdateHandler(t, model.RoleAdminUser,
			`{"id":`+itoa(tok.Id)+`,"name":"owned","remain_quota":5,"expired_time":-1}`)
		if resp.Success {
			t.Fatalf("owner role=%d：期望拒绝，实际成功", owner.Role)
		}
	}
}

// TestDeleteUserToken_AdminDeletesOtherUsersToken 校验管理员能删除他人令牌，
// 且删除后令牌行确实消失。
func TestDeleteUserToken_AdminDeletesOtherUsersToken(t *testing.T) {
	target := seedCleanUser(t, "del-target", model.RoleCommonUser, "del-target-token")
	tok := seedOwnedToken(t, target, "deltoken00000000000000000000000000000000000000000", model.TokenStatusEnabled, 1_000_000)

	resp := runDeleteHandler(t, model.RoleAdminUser, tok.Id)
	if !resp.Success {
		t.Fatalf("success = false, message = %q", resp.Message)
	}

	var count int64
	model.DB.Model(&model.Token{}).Where("id = ?", tok.Id).Count(&count)
	if count != 0 {
		t.Fatalf("令牌行仍然存在，count=%d", count)
	}
}

// TestDeleteUserToken_RejectsHigherRoleOwner 校验删除同样受角色边界约束。
func TestDeleteUserToken_RejectsHigherRoleOwner(t *testing.T) {
	root := seedCleanUser(t, "del-root", model.RoleRootUser, "del-root-token")
	tok := seedOwnedToken(t, root, "delroot00000000000000000000000000000000000000000", model.TokenStatusEnabled, 1_000_000)

	resp := runDeleteHandler(t, model.RoleAdminUser, tok.Id)
	if resp.Success {
		t.Fatal("admin 不应能删除 root 名下的令牌")
	}
}

// itoa 把 int 转成字符串，便于拼 JSON 请求体。
// itoa converts an int to a string for building JSON request bodies.
func itoa(v int) string {
	return strconv.Itoa(v)
}
