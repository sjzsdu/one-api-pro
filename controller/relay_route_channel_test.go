// relay_route_channel_test.go 重试路由排除本轮已尝试渠道
// Ensures a retry never re-rolls a channel that already failed in this request.
// 版本: v0.0.29
// 日期: 2026-12-16
// 作者: opencode
package controller

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/modelbus/one-api-pro/common"
	"github.com/modelbus/one-api-pro/common/config"
	"github.com/modelbus/one-api-pro/model"
	"gorm.io/gorm"
)

// setupRouteChannelFixture 建 3 个同模型渠道，返回可直接喂给 routeChannel 的上下文。
// Creates three channels bound to one model and a context routeChannel accepts.
func setupRouteChannelFixture(t *testing.T) *gin.Context {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	oldDB, oldMemory, oldRedis := model.DB, config.MemoryCacheEnabled, common.RedisEnabled
	model.DB = db
	config.MemoryCacheEnabled = false
	common.RedisEnabled = false
	t.Cleanup(func() {
		model.DB = oldDB
		config.MemoryCacheEnabled = oldMemory
		common.RedisEnabled = oldRedis
		sqlDB.Close()
	})
	model.InitModelCapabilityCache(db)
	if err := db.AutoMigrate(&model.Channel{}, &model.ModelCatalog{}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{21, 22, 23} {
		db.Create(&model.Channel{Id: id, Name: "route-probe", Type: 1, Status: model.ChannelStatusEnabled, Models: "route-probe", Group: "default"})
	}

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions",
		bytes.NewBufferString(`{"model":"route-probe","messages":[{"role":"user","content":"hi"}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	return c
}

// 同一请求里失败过的渠道必须整体排除：只排上一个失败渠道时，
// 池子里有多个坏渠道重试还会撞上（2026-12 反馈）。
func TestRouteChannel_ExcludesEveryAttemptedChannel(t *testing.T) {
	c := setupRouteChannelFixture(t)

	ch, err := routeChannel(c, "default", "route-probe", 1, false, map[int]bool{21: true, 22: true})
	if err != nil {
		t.Fatalf("routeChannel: %v", err)
	}
	if ch.Id != 23 {
		t.Fatalf("routeChannel returned #%d, want the only untried channel #23", ch.Id)
	}

	if _, err := routeChannel(c, "default", "route-probe", 1, false, map[int]bool{21: true, 22: true, 23: true}); err == nil {
		t.Fatal("routeChannel should fail once every channel was attempted")
	} else if !strings.Contains(err.Error(), "no available channel") {
		t.Fatalf("err = %v, want no available channel", err)
	}
}

// 不传排除集合时行为保持不变：候选渠道全部可用，随机返回其中之一。
func TestRouteChannel_NoExclusionKeepsAllCandidates(t *testing.T) {
	c := setupRouteChannelFixture(t)
	for i := 0; i < 20; i++ {
		ch, err := routeChannel(c, "default", "route-probe", 1, false, nil)
		if err != nil {
			t.Fatalf("routeChannel: %v", err)
		}
		if ch.Id != 21 && ch.Id != 22 && ch.Id != 23 {
			t.Fatalf("routeChannel returned #%d, want one of 21/22/23", ch.Id)
		}
	}
}
