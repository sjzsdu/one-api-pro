package channelrouter

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/modelbus/one-api-pro/model"
)

func TestExcludedChannelFilter(t *testing.T) {
	candidates := []*model.Channel{{Id: 1}, {Id: 2}, {Id: 3}}
	got := (&ExcludedChannelFilter{}).Filter(context.Background(), candidates, &RouteRequest{ExcludedChannelId: 2})
	if len(got) != 2 || got[0].Id != 1 || got[1].Id != 3 {
		t.Fatalf("Filter() = %#v", got)
	}
}

// 批量排除：重试循环要把本轮已经失败过的渠道一次性全部排掉，
// 否则池子里有多个坏渠道时重试还会撞上（2026-12 反馈）。
func TestExcludedChannelFilter_BatchIds(t *testing.T) {
	candidates := []*model.Channel{{Id: 1}, {Id: 2}, {Id: 3}, {Id: 4}}
	got := (&ExcludedChannelFilter{}).Filter(context.Background(), candidates, &RouteRequest{ExcludedChannelIds: []int{2, 4}})
	if len(got) != 2 || got[0].Id != 1 || got[1].Id != 3 {
		t.Fatalf("Filter(batch) = %#v", got)
	}
}

// 单个与批量字段取并集，老调用方（只传 ExcludedChannelId）语义不变。
func TestExcludedChannelFilter_UnionWithSingleId(t *testing.T) {
	candidates := []*model.Channel{{Id: 1}, {Id: 2}, {Id: 3}, {Id: 4}}
	got := (&ExcludedChannelFilter{}).Filter(context.Background(), candidates, &RouteRequest{ExcludedChannelId: 1, ExcludedChannelIds: []int{3, 4}})
	if len(got) != 1 || got[0].Id != 2 {
		t.Fatalf("Filter(union) = %#v", got)
	}
}

func TestExcludedChannelFilter_AllExcluded(t *testing.T) {
	candidates := []*model.Channel{{Id: 1}, {Id: 2}}
	got := (&ExcludedChannelFilter{}).Filter(context.Background(), candidates, &RouteRequest{ExcludedChannelIds: []int{1, 2}})
	if len(got) != 0 {
		t.Fatalf("Filter(all) = %#v", got)
	}
}

// 全部渠道都尝试过时，路由要报「已被本次请求排除」，而不是重新随机一个。
func TestRoute_AllAttemptedChannelsReportedAsExcluded(t *testing.T) {
	r := NewChannelRouter()
	candidates := []*model.Channel{
		{Id: 1, Status: model.ChannelStatusEnabled},
		{Id: 2, Status: model.ChannelStatusEnabled},
	}
	_, err := r.Route(context.Background(), &RouteRequest{Group: "default", Model: "m", ExcludedChannelIds: []int{1, 2}}, candidates)
	var noAvailable *NoAvailableChannelError
	if !errors.As(err, &noAvailable) {
		t.Fatalf("Route() err = %v, want NoAvailableChannelError", err)
	}
	if reason := noAvailable.Reason(); !strings.Contains(reason, "已被本次请求排除") {
		t.Fatalf("Reason() = %q", reason)
	}
}
