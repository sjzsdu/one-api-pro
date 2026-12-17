package channelrouter

import (
	"context"

	"github.com/modelbus/one-api-pro/model"
)

type RouteRequest struct {
	Group               string
	Model               string
	UserId              int
	IgnoreFirstPriority bool
	SessionKey          string
	ExcludedChannelId   int
	// ExcludedChannelIds 是本次请求已经失败过的全部渠道，重试时整体排除。
	// 只排上一个失败渠道时，池子里有多个坏渠道会反复抽中（2026-12 反馈）。
	// ExcludedChannelIds lists every channel this request already failed on.
	ExcludedChannelIds []int
}

type ChannelFilter interface {
	Name() string
	Filter(ctx context.Context, candidates []*model.Channel, req *RouteRequest) []*model.Channel
}

type ChannelSelector interface {
	Select(ctx context.Context, candidates []*model.Channel, req *RouteRequest) (*model.Channel, error)
}
