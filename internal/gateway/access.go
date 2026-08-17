package gateway

import (
	"context"
	"errors"
	"strings"
)

type AccessResolver struct {
	Next       Resolver
	AllowedIDs map[string]bool
	Required   bool
}

func (r AccessResolver) Resolve(ctx context.Context, identity Identity, actorID string) (string, string, error) {
	if r.Next == nil {
		return "", "", errors.New("access resolver is not configured")
	}
	if len(r.AllowedIDs) == 0 {
		if r.Required {
			return "", "", errors.New("provider user allowlist is required")
		}
		return r.Next.Resolve(ctx, identity, actorID)
	}
	if !r.AllowedIDs[identity.Provider+":"+identity.ExternalUserID] && !r.AllowedIDs[identity.ExternalUserID] {
		return "", "", errors.New("provider user is not a workspace member")
	}
	return r.Next.Resolve(ctx, identity, actorID)
}

func ParseAllowedUsers(value string) map[string]bool {
	result := map[string]bool{}
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			result[item] = true
		}
	}
	return result
}
