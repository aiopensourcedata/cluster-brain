package ai

import (
	"encoding/json"

	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

func (s *Service) Preview(p policy.Principal, target tools.Target) (json.RawMessage, error) {
	scope, err := s.registry.Scope(p, target, true)
	if err != nil {
		return nil, err
	}
	_, key := s.snapshot()
	return scope.Public(append(append([]string{}, s.known...), key)...)
}
func (s *Service) investigationScope(p policy.Principal, r Investigation) (tools.Scope, error) {
	scope, err := s.registry.Scope(p, r.Target, r.IncludeRelated)
	if err != nil {
		return scope, err
	}
	if r.IncludeRelated && scope.Version != r.ScopeVersion {
		return scope, tools.ErrScopeChanged
	}
	return scope, nil
}
