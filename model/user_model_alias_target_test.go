// user_model_alias_target_test.go 别名候选项来源范围回归测试
// Ensures saved alias candidates keep their scope even after leaving the account group.
// 版本: v0.0.29
// 日期: 2026-12-01
// 作者: opencode
package model

import (
	"context"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// TestGetUserAliasTargets_SavedCandidateInLabelScope verifies that a saved candidate which left
// the account group still reaches the label scope and the catalog lookup, without widening the
// list of models the account may actually call.
// 版本: v0.0.29
// 日期: 2026-12-01
func TestGetUserAliasTargets_SavedCandidateInLabelScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&User{}, &UserModelAlias{}, &Ability{}, &Channel{}, &ModelCatalog{}); err != nil {
		t.Fatal(err)
	}
	withTestDB(t, db)
	if err = db.Create(&User{Id: 501, Username: "alias-scope", Group: "default", AccessToken: "scope", AffCode: "scope"}).Error; err != nil {
		t.Fatal(err)
	}
	// 当前分组仍然可用的模型
	if err = db.Create(&Ability{Group: "default", Model: "chat-model", ChannelId: 1, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	// 候选模型仍由启用渠道提供，但已不在该账号分组内
	if err = db.Create(&Channel{Id: 2, Type: 17, Status: ChannelStatusEnabled, Group: "vip", Models: "vip-only-model"}).Error; err != nil {
		t.Fatal(err)
	}
	// 分组调整之前保存的别名
	if err = db.Create(&UserModelAlias{UserId: 501, Alias: "chat-tool", TargetModel: "vip-only-model", TargetsJSON: `[{"model":"vip-only-model","weight":1}]`}).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&ModelCatalog{Provider: "ali", ModelName: "vip-only-model", ContextLength: 128000}).Error; err != nil {
		t.Fatal(err)
	}

	catalog, err := GetUserAliasTargets(context.Background(), 501)
	if err != nil {
		t.Fatal(err)
	}
	// 可用列表只反映当前分组，前端据此校验能否新增候选
	if len(catalog.Available) != 1 || catalog.Available[0] != "chat-model" {
		t.Fatalf("available list must stay limited to the account group: %+v", catalog.Available)
	}
	if !hasModelName(catalog.Labeled, "vip-only-model") {
		t.Fatalf("saved candidate missing from label scope: %+v", catalog.Labeled)
	}
	found := false
	for _, item := range catalog.Metadata {
		if item.ModelName == "vip-only-model" && item.Provider == "ali" {
			found = true
		}
	}
	if !found {
		t.Fatalf("saved candidate catalog metadata missing: %+v", catalog.Metadata)
	}
}

// hasModelName reports whether the list contains the given model name.
// 版本: v0.0.29
// 日期: 2026-12-01
func hasModelName(names []string, target string) bool {
	for _, name := range names {
		if name == target {
			return true
		}
	}
	return false
}
