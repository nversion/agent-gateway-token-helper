package harness

import (
	"errors"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
)

const desktopPolicy = `SOFTWARE\Policies\Claude`

func desktopConflict(system bool) error {
	if system {
		return nil
	}
	has, err := change.HasValues(true, desktopPolicy)
	if err == nil && has {
		err = errors.New(`per-user settings have no effect while HKLM\` + desktopPolicy + ` has values; use --system`)
	}
	return err
}

func planDesktop(o Options) (change.Change, error) {
	values, err := desktopValues(o)
	if err != nil {
		return nil, err
	}
	return &change.Registry{
		Machine: o.System,
		Key:     desktopPolicy,
		Values:  values,
		Owned:   desktopKeys,
		Ours: func(cur map[string]string) bool {
			return isHelper(cur["inferenceCredentialHelper"])
		},
		// An empty key under HKLM may still count as machine policy.
		DropKey: true,
	}, nil
}
