package ai

import (
	"context"
	"errors"
	"strings"

	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
)

func streamTextAnswer(ctx context.Context, provider Provider, messages []Message, known []string, emit Emit) (string, error) {
	answer := ""
	pending := ""
	// Redact complete lines rather than individual tokens: secrets may straddle deltas.
	flush := func(force bool) error {
		for {
			end := strings.IndexByte(pending, '\n')
			if end < 0 {
				if !force {
					return nil
				}
				end = len(pending)
			} else {
				end++
			}
			if end == 0 {
				return nil
			}
			if strings.Contains(pending[:end], "-----BEGIN") {
				if !force && !strings.Contains(pending, "-----END") {
					return nil
				}
				end = len(pending)
			}
			clean := sanitize.Text(pending[:end], known...)
			pending = pending[end:]
			if err := emit("token", map[string]string{"text": clean}); err != nil {
				return err
			}
			if pending == "" {
				return nil
			}
		}
	}
	if err := emit("progress", map[string]string{"message": "Synthesizing findings from collected evidence"}); err != nil {
		return "", err
	}
	err := provider.Stream(ctx, Generation{Messages: messages, MaxTokens: 512}, func(delta string) error {
		if len(answer)+len(delta) > 16<<10 {
			return errors.New("model response exceeded the output limit")
		}
		answer += delta
		pending += delta
		return flush(false)
	})
	if err != nil {
		return "", err
	}
	if err = flush(true); err != nil {
		return "", err
	}
	return answer, nil
}
