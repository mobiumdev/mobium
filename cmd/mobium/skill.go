package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/skills"
	"github.com/spf13/cobra"
)

func newSkillCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Install the agent skill that teaches the mobium CLI, or print it",
		Long: "The mobile-check skill teaches an agent the loop, the locators and WebView\n" +
			"contexts, and that a command reporting success is not evidence the app did\n" +
			"anything. It is carried in this binary, so it matches the commands this\n" +
			"binary has.",
	}
	cmd.AddCommand(newSkillInstallCmd(), newSkillShowCmd())
	return cmd
}

func newSkillInstallCmd() *cobra.Command {
	var dir string
	var user bool
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Write the mobile-check skill where an agent finds it",
		Long: "Writes <dir>/mobile-check/SKILL.md. The default is .claude/skills in the\n" +
			"current folder, where Claude Code finds a project's skills; --user writes\n" +
			"it to ~/.claude/skills for every project. Run it again after updating\n" +
			"mobium to bring the skill up to date.",
		Example: "  mobium skill install\n" +
			"  mobium skill install --user\n" +
			"  mobium skill install --dir .agents/skills",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if user {
				if cmd.Flags().Changed("dir") {
					return mobiumerr.New(mobiumerr.InvalidArgument, "--user and --dir name two places: give one")
				}
				home, err := os.UserHomeDir()
				if err != nil {
					return mobiumerr.New(mobiumerr.Unclassified, "no home folder for --user: %w", err)
				}
				dir = filepath.Join(home, ".claude", "skills")
			}
			path, state, err := installSkill(dir)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", state, path)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", filepath.Join(".claude", "skills"), "Folder of skills to write mobile-check/SKILL.md into")
	cmd.Flags().BoolVar(&user, "user", false, "Write it to ~/.claude/skills, for every project")
	return cmd
}

func newSkillShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Print the mobile-check skill",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := fmt.Fprint(cmd.OutOrStdout(), skills.MobileCheck)
			return err
		},
	}
}

// installSkill writes the skill into dir and says whether it was new,
// changed or already the same, so a rerun after an update shows its effect.
func installSkill(dir string) (path, state string, err error) {
	path = filepath.Join(dir, skills.MobileCheckName, "SKILL.md")
	want := []byte(skills.MobileCheck)
	state = "installed"
	if have, err := os.ReadFile(path); err == nil {
		if bytes.Equal(have, want) {
			abs, _ := filepath.Abs(path)
			return abs, "already current", nil
		}
		state = "updated"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", "", mobiumerr.New(mobiumerr.Unclassified, "cannot make %s: %w", filepath.Dir(path), err)
	}
	// Written beside it and renamed, so an agent reading it mid-write never
	// sees half a skill.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".SKILL-*.md")
	if err != nil {
		return "", "", mobiumerr.New(mobiumerr.Unclassified, "cannot write in %s: %w", filepath.Dir(path), err)
	}
	if _, err := tmp.Write(want); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", "", mobiumerr.New(mobiumerr.Unclassified, "cannot write %s: %w", tmp.Name(), err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return "", "", err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		os.Remove(tmp.Name())
		return "", "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return "", "", mobiumerr.New(mobiumerr.Unclassified, "cannot write %s: %w", path, err)
	}
	abs, _ := filepath.Abs(path)
	return abs, state, nil
}
