// api_test.go 校验 API 路由树可正常构建，并守住关键路径的注册。
// Verifies the API route tree builds and guards key path registrations.
//
// 版本: v0.0.29
// 日期: 2026-11-30
// 作者: opencode
package router

import (
	"testing"

	"github.com/gin-gonic/gin"
)

// TestSetApiRouter_BuildsAndRegistersAdminTokenMint 验证两点：
//  1. 路由树能正常构建——gin 在同一层级混用静态段（/token/user）与通配段（/token/:id）时
//     会直接 panic，这里一旦冲突测试就会失败而不是等到运行时才炸；
//  2. 管理员代发/改/删令牌的三个接口都已注册。
func TestSetApiRouter_BuildsAndRegistersAdminTokenMint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetApiRouter(engine)

	want := map[string]bool{
		"POST /api/token/user":       false,
		"PUT /api/token/user":        false,
		"DELETE /api/token/user/:id": false,
	}
	for _, route := range engine.Routes() {
		key := route.Method + " " + route.Path
		if _, ok := want[key]; ok {
			want[key] = true
		}
	}
	for key, found := range want {
		if !found {
			t.Fatalf("%s 未注册", key)
		}
	}
}
