package api

import (
	"reflect"
	"testing"
)

func TestParseGitBranchOverview(t *testing.T) {
	input := "*\x00refs/heads/main\x00abc1234\x00origin/main\x00[ahead 2]\x00abc1234\x00Main work\n" +
		" \x00refs/remotes/origin/main\x00abc1234\x00\x00\x00abc1234\x00Remote main\n" +
		" \x00refs/remotes/origin/HEAD\x00abc1234\x00\x00\x00abc1234\x00Default\n"
	got := parseGitBranchOverview(input)
	if len(got.Local) != 1 || got.Local[0].Name != "main" || got.Local[0].Upstream != "origin/main" || got.Local[0].Ahead != 2 {
		t.Fatalf("local=%+v", got.Local)
	}
	if len(got.Remote) != 1 || got.Remote[0].Name != "origin/main" {
		t.Fatalf("remote=%+v", got.Remote)
	}
}

func TestParseBranchOverviewCountsAndCommits(t *testing.T) {
	ahead, behind := parseBranchCounts("[ahead 12, behind 3]")
	if ahead != 12 || behind != 3 {
		t.Fatalf("ahead=%d behind=%d", ahead, behind)
	}
	commits := parseBranchOverviewCommits("abc1234\tfix: branch preview\ndef5678\tfeat: another commit\n")
	if !reflect.DeepEqual(commits, []gitBranchOverviewCommit{{Hash: "abc1234", Subject: "fix: branch preview"}, {Hash: "def5678", Subject: "feat: another commit"}}) {
		t.Fatalf("commits=%+v", commits)
	}
}

func TestParseBranchMergeCounts(t *testing.T) {
	ahead, behind := parseBranchMergeCounts("7\t3\n")
	if ahead != 3 || behind != 7 {
		t.Fatalf("source ahead=%d behind=%d, want 3 and 7", ahead, behind)
	}
	if ahead, behind = parseBranchMergeCounts("invalid"); ahead != 0 || behind != 0 {
		t.Fatalf("invalid counts=%d/%d", ahead, behind)
	}
}
