package plugin

import (
	"encoding/json"
	"fmt"
	"strconv"

	"git.zabbix.com/ap/plugin-support/plugin"
	"git.zabbix.com/ap/plugin-support/zbxerr"
)

const Name = "PHPFPM"

type Plugin struct {
	plugin.Base
	options   Options
	resources resourceCollector
}

var Impl Plugin

func (p *Plugin) Export(key string, rawParams []string, _ plugin.ContextProvider) (result interface{}, err error) {
	params, _, _, err := metrics[key].EvalParams(rawParams, nil)
	if err != nil {
		return nil, err
	}

	switch key {
	case keyPoolList:
		pools, err := p.loadPools(true)
		if err != nil {
			return nil, err
		}

		res, err := json.Marshal(pools)
		if err != nil {
			return nil, zbxerr.ErrorCannotMarshalJSON.Wrap(err)
		}

		result = string(res)

	case keyPoolStatus:
		pool, err := p.findPool(params["Pool"])
		if err != nil {
			return nil, zbxerr.ErrorEmptyResult.Wrap(err)
		}

		ps, err := pool.GetStatus(p.options.Timeout)
		if err != nil {
			return nil, err
		}

		res, err := json.Marshal(ps)
		if err != nil {
			return nil, zbxerr.ErrorCannotMarshalJSON.Wrap(err)
		}

		result = string(res)

	case keyPoolStatusFull:
		pool, err := p.findPool(params["Pool"])
		if err != nil {
			return nil, zbxerr.ErrorEmptyResult.Wrap(err)
		}

		result, err = pool.GetFullStatus(p.options.Timeout)
		if err != nil {
			return nil, err
		}

	case keyPoolPing:
		pool, err := p.findPool(params["Pool"])
		if err != nil {
			return nil, zbxerr.ErrorEmptyResult.Wrap(err)
		}

		res, err := pool.Ping(p.options.Timeout)
		if err != nil {
			return nil, err
		}
		result = strconv.Itoa(res)

	case keyPoolResources:
		pool, err := p.findPool(params["Pool"])
		if err != nil {
			return nil, zbxerr.ErrorEmptyResult.Wrap(err)
		}

		resources, err := p.resources.collect(pool, p.options.Timeout)
		if err != nil {
			return nil, err
		}
		res, err := json.Marshal(resources)
		if err != nil {
			return nil, zbxerr.ErrorCannotMarshalJSON.Wrap(err)
		}
		result = string(res)

	case keyPoolDiscovery:
		pools, err := p.loadPools(true)
		if err != nil {
			return nil, err
		}

		var discoveryPools []PoolDiscovery
		for _, pool := range pools {
			discoveryPools = append(discoveryPools, PoolDiscovery{
				ID:             pool.ID,
				Name:           pool.Name,
				Listen:         pool.Listen,
				ListenType:     pool.ListenType,
				ConfigPath:     pool.ConfigPath,
				StatusPath:     pool.StatusPath,
				PingPath:       pool.PingPath,
				ProcessManager: pool.ProcessManager,
			})
		}

		res, err := json.Marshal(discoveryPools)
		if err != nil {
			return nil, zbxerr.ErrorCannotMarshalJSON.Wrap(err)
		}

		result = string(res)
	}

	return result, nil
}

func (p *Plugin) findPool(selector string) (*Pool, error) {
	pools, err := p.loadPools(false)
	if err != nil {
		return nil, err
	}

	return resolvePool(pools, selector)
}

func (p *Plugin) loadPools(logWarnings bool) ([]Pool, error) {
	pools, warnings, err := getPools()
	if logWarnings {
		for _, warning := range warnings {
			p.Warningf("PHP-FPM discovery: %s", warning)
		}
	}
	return pools, err
}

func resolvePool(pools []Pool, selector string) (*Pool, error) {
	for i := range pools {
		if pools[i].ID == selector {
			return &pools[i], nil
		}
	}

	match := -1
	for i := range pools {
		if pools[i].Name != selector {
			continue
		}
		if match != -1 {
			return nil, fmt.Errorf("pool name %q is ambiguous; use {#POOL_ID} from phpfpm.pool.discovery", selector)
		}
		match = i
	}
	if match != -1 {
		return &pools[match], nil
	}

	return nil, fmt.Errorf("pool %q not found", selector)
}
