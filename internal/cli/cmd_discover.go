package cli

import (
	"context"
	"fmt"
	"strings"

	"nrm/internal/github"
)

func (a *App) cmdDiscover(ctx context.Context, args []string) error {
	topic := "programming-language"
	limit := 15
	var queryParts []string

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--topic", "-t":
			if i+1 >= len(args) {
				return fmt.Errorf("--topic requires a value")
			}
			topic = args[i+1]
			i++
		default:
			queryParts = append(queryParts, args[i])
		}
	}
	query := strings.Join(queryParts, " ")

	a.UI.Info("Searching GitHub (topic:%s %s)...", topic, query)
	client := github.NewClient()
	repos, err := client.SearchLanguages(ctx, topic, query, limit)
	if err != nil {
		return err
	}
	if len(repos) == 0 {
		a.UI.Warn("No repositories found for topic:%s %q", topic, query)
		return nil
	}

	var rows [][]string
	for _, r := range repos {
		desc := r.Description
		if len(desc) > 58 {
			desc = desc[:55] + "..."
		}
		lang := r.Language
		if lang == "" {
			lang = "-"
		}
		rows = append(rows, []string{
			r.FullName,
			fmt.Sprintf("%d", r.Stars),
			lang,
			desc,
		})
	}
	a.UI.Table([]string{"REPOSITORY", "STARS", "LANG", "DESCRIPTION"}, rows)
	a.UI.Info("Install any compatible release with: %s", a.UI.Bold("nrm get <owner/repo>"))
	return nil
}

func (a *App) cmdGet(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: nrm get <owner/repo>[@tag]")
	}
	if !strings.Contains(args[0], "/") {
		return fmt.Errorf("expected <owner/repo> (e.g. ziglang/zig), got %q", args[0])
	}
	return a.installIntoDir(ctx, ".", args[:1])
}

func splitGitHubSpec(spec string) (string, string) {
	parts := strings.SplitN(spec, "@", 2)
	if len(parts) == 2 && parts[1] != "" {
		return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	}
	return strings.TrimSpace(spec), "latest"
}

func builtinRepoAlias(ownerRepo string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(ownerRepo)) {
	case "rust-lang/rust":
		return "rust", true
	case "golang/go":
		return "go", true
	case "nodejs/node":
		return "node", true
	case "python/cpython":
		return "python", true
	case "oven-sh/bun":
		return "bun", true
	default:
		return "", false
	}
}
