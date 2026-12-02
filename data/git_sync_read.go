package data

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// gitBranchFormat is the for-each-ref line of one local branch: name, head,
// upstream, upstream track ("ahead 1, behind 2", "gone") and committer date,
// tab separated.
const gitBranchFormat = "%(refname:short)%09%(objectname)%09%(upstream:short)%09%(upstream:track,nobracket)%09%(committerdate:iso-strict)"

// readGitBranches lists the repo's local branches as branch fields.
func readGitBranches(ctx context.Context, run CommandRunner, repo Record, _ GitSyncOptions) ([]map[string]any, string, error) {
	dir := strings.TrimSpace(repo.Text("path"))
	if dir == "" {
		return nil, "no path", nil
	}
	dir = cleanLinkPath(dir)
	out, err := run(ctx, dir, "git", "for-each-ref", "--format="+gitBranchFormat, "refs/heads")
	if err != nil {
		return nil, "", err
	}
	base := strings.TrimSpace(repo.Text("defaultBranch"))
	mergedInto := base
	if mergedInto == "" {
		mergedInto = "HEAD"
	}
	merged := map[string]bool{}
	if list, err := run(ctx, dir, "git", "branch", "--merged", mergedInto, "--format=%(refname:short)"); err == nil {
		for _, line := range strings.Split(string(list), "\n") {
			if name := strings.TrimSpace(line); name != "" {
				merged[name] = true
			}
		}
	}
	name := repo.Text("name")
	return ParseGitBranches(string(out), name, func(branch string) bool { return merged[branch] && branch != base }), "", nil
}

// ParseGitBranches reads for-each-ref output in gitBranchFormat into branch
// fields of repo; merged says whether a branch is merged.
func ParseGitBranches(out, repo string, merged func(string) bool) []map[string]any {
	var rows []map[string]any
	for _, line := range strings.Split(out, "\n") {
		parts := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(parts) < 5 || strings.TrimSpace(parts[0]) == "" {
			continue
		}
		ahead, behind := parseGitTrack(parts[3])
		row := map[string]any{
			"name": parts[0], "repo": repo, "head": parts[1], "upstream": parts[2],
			"ahead": ahead, "behind": behind, "lastCommitAt": parts[4], "merged": merged != nil && merged(parts[0]),
		}
		rows = append(rows, row)
	}
	return rows
}

var gitTrackRe = regexp.MustCompile(`(ahead|behind) (\d+)`)

// parseGitTrack reads "ahead 1, behind 2" (either part may be missing).
func parseGitTrack(track string) (ahead, behind int) {
	for _, m := range gitTrackRe.FindAllStringSubmatch(track, -1) {
		n, _ := strconv.Atoi(m[2])
		if m[1] == "ahead" {
			ahead = n
		} else {
			behind = n
		}
	}
	return ahead, behind
}

// ghPRFields are the gh pr list --json fields the sync reads.
const ghPRFields = "number,url,title,state,isDraft,author,headRefName,baseRefName,updatedAt,statusCheckRollup"

// readGitHubPRs lists the repo's pull requests (every state) as pr fields.
func readGitHubPRs(ctx context.Context, run CommandRunner, repo Record, opts GitSyncOptions) ([]map[string]any, string, error) {
	dir := strings.TrimSpace(repo.Text("path"))
	if dir == "" {
		return nil, "no path", nil
	}
	if remote := repo.Text("remoteUrl"); !strings.Contains(strings.ToLower(remote), "github.com") {
		return nil, "no GitHub remote", nil
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 100
	}
	out, err := run(ctx, cleanLinkPath(dir), "gh", "pr", "list", "--state", "all", "--limit", strconv.Itoa(limit), "--json", ghPRFields)
	if err != nil {
		return nil, "", err
	}
	rows, err := ParseGitHubPRs(out, repo.Text("name"))
	return rows, "", err
}

// ghPR is one entry of gh pr list --json.
type ghPR struct {
	Number      int    `json:"number"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	State       string `json:"state"`
	IsDraft     bool   `json:"isDraft"`
	HeadRefName string `json:"headRefName"`
	BaseRefName string `json:"baseRefName"`
	UpdatedAt   string `json:"updatedAt"`
	Author      struct {
		Login string `json:"login"`
	} `json:"author"`
	StatusCheckRollup []struct {
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		State      string `json:"state"`
	} `json:"statusCheckRollup"`
}

// ghPRURLParts reads owner, repo and number from a GitHub pull request URL.
var ghPRURLParts = regexp.MustCompile(`github\.com/([^/\s]+)/([^/\s]+)/pull/(\d+)`)

// ParseGitHubPRs reads gh pr list --json output into pr fields of repo.
func ParseGitHubPRs(out []byte, repo string) ([]map[string]any, error) {
	var prs []ghPR
	if err := json.Unmarshal(out, &prs); err != nil {
		return nil, fmt.Errorf("gh pr list: %w", err)
	}
	rows := make([]map[string]any, 0, len(prs))
	for _, pr := range prs {
		row := map[string]any{
			"url": pr.URL, "number": pr.Number, "title": pr.Title, "state": strings.ToLower(pr.State),
			"draft": pr.IsDraft, "author": pr.Author.Login, "headBranch": pr.HeadRefName, "baseBranch": pr.BaseRefName,
			"repo": repo, "checks": prChecks(pr), "lastActivityAt": pr.UpdatedAt,
		}
		if m := ghPRURLParts.FindStringSubmatch(pr.URL); m != nil {
			row["owner"] = m[1]
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// checkFailWords mark a failed check run (conclusion or state);
// checkPendingStates mark one that has not finished.
var (
	checkFailWords     = []string{"FAIL", "ERROR", "CANCEL", "TIMED_OUT", "ACTION_REQUIRED"}
	checkPendingStates = map[string]bool{"": true, "PENDING": true, "EXPECTED": true}
)

// prChecks sums the check runs up: failing when one failed, pending while
// one runs, passing when all passed, none when there are none.
func prChecks(pr ghPR) string {
	sum := "none"
	for _, c := range pr.StatusCheckRollup {
		result := strings.ToUpper(c.Conclusion + c.State)
		if slices.ContainsFunc(checkFailWords, func(w string) bool { return strings.Contains(result, w) }) {
			return "failing"
		}
		running := c.Status != "" && !strings.EqualFold(c.Status, "COMPLETED")
		if checkPendingStates[result] || running {
			sum = "pending"
		} else if sum == "none" {
			sum = "passing"
		}
	}
	return sum
}
