//go:build !windows

package windowsoptimize

import "context"

func QueryCandidateServiceConfigs(context.Context) (map[string]ServiceConfig, []string, error) {
	return map[string]ServiceConfig{}, nil, ErrWindowsOnly
}
