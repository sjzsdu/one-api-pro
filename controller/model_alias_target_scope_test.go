// model_alias_target_scope_test.go 已保存候选来源标签回归测试
// Ensures saved alias candidates keep provider labels after leaving the account group.
// 版本: v0.0.29
// 日期: 2026-12-01
// 作者: opencode
package controller

import (
	"context"
	"fmt"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/modelbus/one-api-pro/model"
	"gorm.io/gorm"
)

// setupAliasSavedCandidateScope 构造「候选仍由启用渠道提供、但已不在账号分组」的场景。
func setupAliasSavedCandidateScope(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:alias-scope-%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err = db.AutoMigrate(&model.User{}, &model.UserModelAlias{}, &model.Ability{}, &model.Channel{}, &model.ModelCatalog{}); err != nil {
		t.Fatal(err)
	}
	old := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = old; sqlDB.Close() })

	db.Create(&model.User{Id: 9, Username: "scope-user", Group: "default", AccessToken: "scope", AffCode: "scope"})
	db.Create(&model.Ability{Group: "default", Model: "chat-model", ChannelId: 1, Enabled: true})
	// Type 17 maps to provider "ali" via the registry.
	db.Create(&model.Channel{Id: 1, Type: 17, Status: model.ChannelStatusEnabled, Group: "default", Models: "chat-model"})
	db.Create(&model.Channel{Id: 2, Type: 17, Status: model.ChannelStatusEnabled, Group: "vip", Models: "vip-only-model"})
	// 分组调整之前保存的别名
	db.Create(&model.UserModelAlias{UserId: 9, Alias: "chat-tool", TargetModel: "vip-only-model", TargetsJSON: `[{"model":"vip-only-model","weight":1}]`})
}

// TestEnrichAliasTargetMetadata_SavedCandidateProviderLabel ensures a saved candidate that left the
// account group still exposes its provider label instead of an unknown source.
// 版本: v0.0.29
// 日期: 2026-12-01
func TestEnrichAliasTargetMetadata_SavedCandidateProviderLabel(t *testing.T) {
	setupAliasSavedCandidateScope(t)
	catalog, err := model.GetUserAliasTargets(context.Background(), 9)
	if err != nil {
		t.Fatal(err)
	}
	providers := map[string]string{}
	for _, item := range enrichAliasTargetMetadata(catalog.Labeled, catalog.Metadata) {
		providers[item.ModelName] = item.Provider
	}
	if providers["vip-only-model"] != "ali" {
		t.Fatalf("saved candidate lost its provider label: %+v", providers)
	}
	if providers["chat-model"] != "ali" {
		t.Fatalf("available candidate lost its provider label: %+v", providers)
	}
}
