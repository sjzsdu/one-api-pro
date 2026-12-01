package controller

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/modelbus/one-api-pro/common/config"
	"github.com/modelbus/one-api-pro/common/ctxkey"
	"github.com/modelbus/one-api-pro/common/helper"
	"github.com/modelbus/one-api-pro/common/network"
	"github.com/modelbus/one-api-pro/common/random"
	"github.com/modelbus/one-api-pro/model"
	"gorm.io/gorm"
	"net/http"
	"strconv"
)

func GetAllTokens(c *gin.Context) {
	userId := c.GetInt(ctxkey.Id)
	p, _ := strconv.Atoi(c.Query("p"))
	if p < 0 {
		p = 0
	}

	order := c.Query("order")
	tokens, err := model.GetAllUserTokens(userId, p*config.ItemsPerPage, config.ItemsPerPage, order)

	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	// remain_quota/used_quota 在 API 边界统一换算为「元」（见 quota_dto.go）。
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    toTokenDTOs(tokens),
	})
	return
}

func SearchTokens(c *gin.Context) {
	userId := c.GetInt(ctxkey.Id)
	keyword := c.Query("keyword")
	tokens, err := model.SearchUserTokens(userId, keyword)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	// remain_quota/used_quota 在 API 边界统一换算为「元」（见 quota_dto.go）。
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    toTokenDTOs(tokens),
	})
	return
}

func GetToken(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	userId := c.GetInt(ctxkey.Id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	token, err := model.GetTokenByIds(id, userId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	// remain_quota/used_quota 在 API 边界统一换算为「元」（见 quota_dto.go）。
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    toTokenDTO(token),
	})
	return
}

func GetTokenStatus(c *gin.Context) {
	tokenId := c.GetInt(ctxkey.TokenId)
	userId := c.GetInt(ctxkey.Id)
	token, err := model.GetTokenByIds(tokenId, userId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	expiredAt := token.ExpiredTime
	if expiredAt == -1 {
		expiredAt = 0
	}
	c.JSON(http.StatusOK, gin.H{
		"object":          "credit_summary",
		"total_granted":   token.RemainQuota,
		"total_used":      0, // not supported currently
		"total_available": token.RemainQuota,
		"expires_at":      expiredAt * 1000,
	})
}

func validateToken(c *gin.Context, token model.Token) error {
	if len(token.Name) > 30 {
		return fmt.Errorf("令牌名称过长")
	}
	if token.Subnet != nil && *token.Subnet != "" {
		err := network.IsValidSubnets(*token.Subnet)
		if err != nil {
			return fmt.Errorf("无效的网段：%s", err.Error())
		}
	}
	return nil
}

func AddToken(c *gin.Context) {
	// remain_quota 以「元」传入，解析后换算回微元（见 quota_dto.go）。
	var req tokenWriteRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	token := req.toToken()
	err = validateToken(c, token)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": fmt.Sprintf("参数错误：%s", err.Error()),
		})
		return
	}

	cleanToken := model.Token{
		UserId:         c.GetInt(ctxkey.Id),
		Name:           token.Name,
		Key:            random.GenerateKey(),
		CreatedTime:    helper.GetTimestamp(),
		AccessedTime:   helper.GetTimestamp(),
		ExpiredTime:    token.ExpiredTime,
		RemainQuota:    token.RemainQuota,
		UnlimitedQuota: token.UnlimitedQuota,
		Models:         token.Models,
		Subnet:         token.Subnet,
	}
	err = cleanToken.Insert()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    toTokenDTO(&cleanToken),
	})
	return
}

// adminTokenCreateRequest 是 POST /api/token/user 的请求体：
// user_id 指定令牌归属用户，remain_quota 以「元」传入（口径与自助建令牌一致，见 quota_dto.go）。
//
// Admin token-mint request: user_id selects the token owner,
// remain_quota is expressed in CNY yuan (same convention as the self-service endpoint).
//
// 版本: v0.0.29
// 日期: 2026-11-30
type adminTokenCreateRequest struct {
	tokenWriteRequest
	UserId int `json:"user_id"`
}

// CreateUserToken handles POST /api/token/user (admin only).
// 管理员代发令牌：为指定用户创建令牌并直接返回新令牌的 sk 密钥，
// 让第三方应用在「用户注册」后自动开户，不需要用户本人登录建令牌。
//
// 权限边界（与 CreateUser 保持一致）：不能为角色等级不低于自己的用户发令牌，
// 避免 admin 越权操作同级或 root 账号；停用用户不给发（其令牌过不了 TokenAuth 校验）。
//
// 版本: v0.0.29
// 日期: 2026-11-30
func CreateUserToken(c *gin.Context) {
	var req adminTokenCreateRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	if req.UserId <= 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "user_id 无效",
		})
		return
	}
	// 目标用户必须存在且处于启用状态。
	target, err := model.GetUserById(req.UserId, false)
	if err != nil {
		message := "目标用户不存在"
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			message = err.Error()
		}
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": message,
		})
		return
	}
	if target.Status != model.UserStatusEnabled {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "目标用户已被禁用",
		})
		return
	}
	myRole := c.GetInt(ctxkey.Role)
	if target.Role >= myRole {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无法为权限大于等于自己的用户创建令牌",
		})
		return
	}
	token := req.tokenWriteRequest.toToken()
	if token.Name == "" {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "令牌名称不能为空",
		})
		return
	}
	err = validateToken(c, token)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": fmt.Sprintf("参数错误：%s", err.Error()),
		})
		return
	}

	cleanToken := model.Token{
		UserId: target.Id,
		Name:   token.Name,
		Key:    random.GenerateKey(),
		// 代发令牌一律建成「启用 + 已用 0」：status/used_quota 不接受调用方传入，
		// 避免有人借 body 伪造用量或直接下发一把停用的令牌。
		Status:         model.TokenStatusEnabled,
		UsedQuota:      0,
		CreatedTime:    helper.GetTimestamp(),
		AccessedTime:   helper.GetTimestamp(),
		ExpiredTime:    token.ExpiredTime,
		RemainQuota:    token.RemainQuota,
		UnlimitedQuota: token.UnlimitedQuota,
		Models:         token.Models,
		Subnet:         token.Subnet,
	}
	err = cleanToken.Insert()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	// remain_quota/used_quota 在 API 边界统一换算为「元」（见 quota_dto.go）；data 内含 sk 密钥。
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    toTokenDTO(&cleanToken),
	})
	return
}

// adminTokenUpdateRequest 是 PUT /api/token/user 的请求体。
// 除 status 外为全量覆盖语义（与自助更新接口一致）；status 用指针区分
// 「未传（不改状态）」与「显式传值（要改状态）」。
//
// Admin token-update request: full-overwrite semantics for every field except status;
// the pointer keeps "status omitted" apart from "status explicitly set".
//
// 版本: v0.0.29
// 日期: 2026-11-30
type adminTokenUpdateRequest struct {
	tokenWriteRequest
	Status *int `json:"status"`
}

// UpdateUserToken handles PUT /api/token/user (admin only).
// 管理员更新指定用户的令牌：加/减额度、停用、恢复启用、收紧模型白名单等。
//
// 与自助接口（PUT /api/token/）的两个差异：
//  1. 目标令牌属于别的用户——自助接口只允许改自己的（GetTokenByIds 限定 user_id）；
//  2. 启用校验基于「提交后」的额度，因此一次调用即可完成「加额度 + 恢复启用」；
//     自助接口校验的是改动前的额度，额度耗尽的令牌必须分两步（先加额度、再启用）。
//
// 权限边界：只能操作角色等级低于自己的用户（root 除外）的令牌，与代发令牌一致。
//
// 版本: v0.0.29
// 日期: 2026-11-30
func UpdateUserToken(c *gin.Context) {
	var req adminTokenUpdateRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	if req.Id == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "令牌 id 无效",
		})
		return
	}
	token := req.toToken()
	err = validateToken(c, token)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": fmt.Sprintf("参数错误：%s", err.Error()),
		})
		return
	}
	stored, err := model.GetTokenById(token.Id)
	if err != nil {
		message := "令牌不存在"
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			message = err.Error()
		}
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": message,
		})
		return
	}
	owner, err := model.GetUserById(stored.UserId, false)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "令牌归属用户不存在",
		})
		return
	}
	myRole := c.GetInt(ctxkey.Role)
	if owner.Role >= myRole {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无权操作权限大于等于自己的用户的令牌",
		})
		return
	}

	stored.Name = token.Name
	stored.ExpiredTime = token.ExpiredTime
	stored.RemainQuota = token.RemainQuota
	stored.UnlimitedQuota = token.UnlimitedQuota
	stored.Models = token.Models
	stored.Subnet = token.Subnet
	if req.Status != nil {
		stored.Status = *req.Status
	}
	// 启用校验基于提交后的额度：额度为 0 且非无限额度时不允许启用。
	if stored.Status == model.TokenStatusEnabled && !stored.UnlimitedQuota && stored.RemainQuota <= 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "令牌可用额度为 0，无法启用，请先设置额度或设置为无限额度",
		})
		return
	}
	err = stored.Update()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	// remain_quota/used_quota 在 API 边界统一换算为「元」（见 quota_dto.go）。
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    toTokenDTO(stored),
	})
	return
}

// DeleteUserToken handles DELETE /api/token/user/:id (admin only).
// 管理员删除指定用户的令牌：终端用户退订、风控封禁等场景。
//
// 注意：删除的是令牌本身，历史消费日志仍保留在日志表（按用户名 / 令牌名可查）。
//
// 权限边界：只能删除角色等级低于自己的用户（root 除外）的令牌，与代发令牌一致。
//
// 版本: v0.0.29
// 日期: 2026-11-30
func DeleteUserToken(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "令牌 id 无效",
		})
		return
	}
	stored, err := model.GetTokenById(id)
	if err != nil {
		message := "令牌不存在"
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			message = err.Error()
		}
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": message,
		})
		return
	}
	owner, err := model.GetUserById(stored.UserId, false)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "令牌归属用户不存在",
		})
		return
	}
	myRole := c.GetInt(ctxkey.Role)
	if owner.Role >= myRole {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无权操作权限大于等于自己的用户的令牌",
		})
		return
	}
	if err := stored.Delete(); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func DeleteToken(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	userId := c.GetInt(ctxkey.Id)
	err := model.DeleteTokenById(id, userId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func UpdateToken(c *gin.Context) {
	userId := c.GetInt(ctxkey.Id)
	statusOnly := c.Query("status_only")
	// remain_quota 以「元」传入，解析后换算回微元（见 quota_dto.go）。
	var req tokenWriteRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	token := req.toToken()
	err = validateToken(c, token)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": fmt.Sprintf("参数错误：%s", err.Error()),
		})
		return
	}
	cleanToken, err := model.GetTokenByIds(token.Id, userId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	if token.Status == model.TokenStatusEnabled {
		if cleanToken.Status == model.TokenStatusExpired && cleanToken.ExpiredTime > 0 && cleanToken.ExpiredTime <= helper.GetTimestamp() {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "令牌已过期，无法启用，请先修改令牌过期时间，或者设置为永不过期",
			})
			return
		}
		if cleanToken.Status == model.TokenStatusExhausted && cleanToken.RemainQuota <= 0 && !cleanToken.UnlimitedQuota {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "令牌可用额度已用尽，无法启用，请先修改令牌剩余额度，或者设置为无限额度",
			})
			return
		}
	}
	if statusOnly != "" {
		cleanToken.Status = token.Status
	} else {
		// If you add more fields, please also update token.Update()
		cleanToken.Name = token.Name
		cleanToken.ExpiredTime = token.ExpiredTime
		cleanToken.RemainQuota = token.RemainQuota
		cleanToken.UnlimitedQuota = token.UnlimitedQuota
		cleanToken.Models = token.Models
		cleanToken.Subnet = token.Subnet
	}
	err = cleanToken.Update()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	// remain_quota/used_quota 在 API 边界统一换算为「元」（见 quota_dto.go）。
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    toTokenDTO(cleanToken),
	})
	return
}
