package plugin

import (
	"git.zabbix.com/ap/plugin-support/metric"
	"git.zabbix.com/ap/plugin-support/plugin"
)

const (
	keyPoolList       = "phpfpm.pool.list"
	keyPoolStatus     = "phpfpm.pool.status"
	keyPoolStatusFull = "phpfpm.pool.status.full"
	keyPoolPing       = "phpfpm.pool.ping"
	keyPoolResources  = "phpfpm.pool.resources"
	keyPoolDiscovery  = "phpfpm.pool.discovery"
)

var paramPool = metric.NewParam("Pool", "Pool instance ID, or a unique legacy pool name.").SetRequired()

var metrics = metric.MetricSet{
	keyPoolList:      metric.New("Returns a list of pools.", nil, false),
	keyPoolDiscovery: metric.New("Returns a list of pools, used for low-level discovery.", nil, false),
	keyPoolStatus: metric.New("Returns realtime status for a given pool.",
		[]*metric.Param{paramPool}, false),
	keyPoolStatusFull: metric.New("Returns full realtime status, including per-process details, for a given pool.",
		[]*metric.Param{paramPool}, false),
	keyPoolPing: metric.New("Returns health for a given pool.",
		[]*metric.Param{paramPool}, false),
	keyPoolResources: metric.New("Returns Linux process resource metrics for a given pool.",
		[]*metric.Param{paramPool}, false),
}

func init() {
	plugin.RegisterMetrics(&Impl, Name, metrics.List()...)
}
