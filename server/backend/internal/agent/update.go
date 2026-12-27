package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"controller/internal/cleanup"
	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/httputil"
	tasks_mgmt "controller/internal/tasks/mgmt"
)

// refreshInterval: how often the discovery job re-checks the repo.
const refreshInterval = 10 * time.Minute

// fetchTimeout bounds one HTTP round-trip to the apk repo.
const fetchTimeout = 30 * time.Second

// maxPackagesTxtBytes caps the packages.txt body the job will read.
const maxPackagesTxtBytes = 1 << 20

// NewUpdateJob discovers the newest agent and bootstrap versions from the repo's
// plaintext packages.txt, feeding Classify/ClassifyBootstrap.
func NewUpdateJob(store *db.DataStore) cleanup.Job {
	return cleanup.Job{
		Name:     "agent-version-refresh",
		Interval: refreshInterval,
		Run:      func() error { return refresh(store) },
	}
}

// refresh seeds the in-memory caches from the persisted row (so classification
// works even if the fetch below fails), then reads packages.txt to find the
// newest controller-agent (on the ExpectedVersion line) and
// controller-agent-bootstrap (any version), persisting and re-caching each.
func refresh(store *db.DataStore) error {
	persisted, err := store.AgentRelease.GetAgentRelease()
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return err
	}
	if persisted.LatestVersion != "" {
		setLatest(persisted.LatestVersion)
	}
	if persisted.BootstrapVersion != "" {
		SetLatestBootstrap(persisted.BootstrapVersion)
	}

	versions, err := fetchPackageVersions(resolveRepoURL(store))
	if err != nil {
		return err
	}

	agentLatest := newestOnLine(versions[tasks_mgmt.PACKAGE_CONTROLLER_AGENT], ExpectedVersion)
	bootstrapLatest := newestAny(versions[tasks_mgmt.PACKAGE_CONTROLLER_AGENT_BOOTSTRAP])

	if agentLatest != "" {
		if err := store.AgentRelease.UpsertAgentVersion(agentLatest); err != nil {
			return err
		}
		setLatest(agentLatest)
		slog.Info("agent: discovered newer available version", "version", agentLatest)
	}
	if bootstrapLatest != "" {
		if err := store.AgentRelease.UpsertBootstrapVersion(bootstrapLatest); err != nil {
			return err
		}
		SetLatestBootstrap(bootstrapLatest)
		slog.Info("agent: discovered newer bootstrap version", "version", bootstrapLatest)
	}
	return nil
}

// resolveRepoURL returns the repo base URL - resolved setting (env/DB override/public mirror),
// falling back to config.GetRepoURL on error.
func resolveRepoURL(store *db.DataStore) string {
	if eff, err := store.GlobalSystemSettings.ResolveEffectiveGlobalSystemSettings(); err == nil && eff.RepoURL != "" {
		return eff.RepoURL
	}
	return config.GetRepoURL()
}

// fetchPackageVersions downloads <repo>/packages.txt and returns each listed
// package's versions (name -> versions).
func fetchPackageVersions(repoURL string) (map[string][]string, error) {
	url := strings.TrimSuffix(repoURL, "/") + "/packages.txt"

	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httputil.NewClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("apk repo returned %s for %s", resp.Status, url)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPackagesTxtBytes))
	if err != nil {
		return nil, err
	}
	return parsePackagesTxt(string(body)), nil
}

// parsePackagesTxt parses a packages.txt body (one "name-version" per line) into
// name -> versions. Lines that don't split (e.g. a stray blank line) are skipped.
func parsePackagesTxt(content string) map[string][]string {
	versions := map[string][]string{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name, version := tasks_mgmt.SplitPackageVersion(line)
		if name == "" {
			continue
		}
		versions[name] = append(versions[name], version)
	}
	return versions
}

// newestOnLine returns the newest version in versions that is on the given
// major.minor line, or "" if none.
func newestOnLine(versions []string, line string) string {
	want, ok := parseVersion(line)
	if !ok {
		return ""
	}
	return newestMatching(versions, func(v semver) bool {
		return v.major == want.major && v.minor == want.minor
	})
}

// newestAny returns the newest version in versions (any line), or "".
func newestAny(versions []string) string {
	return newestMatching(versions, func(semver) bool { return true })
}

// newestMatching returns the newest version in versions whose parsed form
// satisfies keep, or "" if none.
func newestMatching(versions []string, keep func(semver) bool) string {
	var best string
	var bestV semver
	for _, s := range versions {
		v, ok := parseVersion(s)
		if !ok || !keep(v) {
			continue
		}
		if best == "" || compare(v, bestV) > 0 {
			bestV = v
			best = s
		}
	}
	return best
}
