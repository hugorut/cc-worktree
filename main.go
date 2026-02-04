package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

// Colors for terminal output
const (
	colorRed    = "\033[0;31m"
	colorGreen  = "\033[0;32m"
	colorYellow = "\033[1;33m"
	colorBlue   = "\033[0;34m"
	colorReset  = "\033[0m"
)

// Config holds the application configuration
type Config struct {
	WorktreeBase  string
	DefaultPrefix string
	AutoInstall   bool
}

var (
	config Config

	// Flags for the root command
	prefix        string
	baseBranch    string
	useExisting   bool
	customDir     string
	noInstall     bool
	initialPrompt string
)

func main() {
	config = loadConfig()

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

var rootCmd = &cobra.Command{
	Use:   "cc-worktree <feature-name> [claude-options...]",
	Short: "Create a git worktree for a feature and launch Claude Code in it",
	Long: `Create a git worktree for a feature and launch Claude Code in it.

Any unrecognized flags after the feature name are passed directly to the claude command.

Common claude flags:
  --continue          Continue the previous conversation
  --resume            Resume a specific conversation
  --model MODEL       Specify the model to use
  --verbose           Enable verbose output
  --allowedTools      Specify allowed tools

Environment Variables:
  CC_WORKTREE_BASE      Base directory for worktrees (default: ../worktrees)
  CC_WORKTREE_PREFIX    Default branch prefix (default: feature)
  CC_WORKTREE_INSTALL   Auto-install dependencies (default: true)`,
	Example: `  cc-worktree add-auth                      # Create feature/add-auth
  cc-worktree fix-bug-123 -b bugfix         # Create bugfix/fix-bug-123
  cc-worktree new-api -B main -p "implement REST API for users"
  cc-worktree old-feature -e                # Use existing branch

  # With claude passthrough flags:
  cc-worktree my-feature -- --continue      # Continue previous conversation
  cc-worktree my-feature -- --model sonnet  # Use specific model`,
	Args:               cobra.MinimumNArgs(1),
	DisableFlagParsing: false,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := checkGitRepo(); err != nil {
			logError(err.Error())
			return err
		}

		featureName := args[0]
		claudeArgs := args[1:]

		if noInstall {
			config.AutoInstall = false
		}

		return createWorktree(config, featureName, claudeArgs)
	},
}

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List all worktrees",
	Long:  "List all git worktrees in the repository",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := checkGitRepo(); err != nil {
			logError(err.Error())
			return err
		}
		listWorktrees()
		return nil
	},
}

var cleanCmd = &cobra.Command{
	Use:   "clean <feature-name>",
	Short: "Remove a worktree",
	Long:  "Remove a git worktree and optionally delete its associated branch",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := checkGitRepo(); err != nil {
			logError(err.Error())
			return err
		}
		return cleanWorktree(config, args[0])
	},
}

func init() {
	rootCmd.Flags().StringVarP(&prefix, "prefix", "b", "", "Branch prefix (default: feature)\nCommon: feature, bugfix, hotfix, chore, refactor")
	rootCmd.Flags().StringVarP(&baseBranch, "base", "B", "", "Base branch to create from (default: current HEAD)")
	rootCmd.Flags().BoolVarP(&useExisting, "existing", "e", false, "Use existing branch instead of creating new one")
	rootCmd.Flags().StringVarP(&customDir, "dir", "d", "", "Custom worktree directory")
	rootCmd.Flags().BoolVarP(&noInstall, "no-install", "n", false, "Skip automatic dependency installation")
	rootCmd.Flags().StringVarP(&initialPrompt, "prompt", "p", "", "Initial prompt to send to Claude Code")

	rootCmd.AddCommand(listCmd)
	rootCmd.AddCommand(cleanCmd)
}

func loadConfig() Config {
	return Config{
		WorktreeBase:  getEnv("CC_WORKTREE_BASE", "../worktrees"),
		DefaultPrefix: getEnv("CC_WORKTREE_PREFIX", "feature"),
		AutoInstall:   getEnv("CC_WORKTREE_INSTALL", "true") == "true",
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// Logging functions
func logInfo(msg string) {
	fmt.Printf("%s\u2139%s %s\n", colorBlue, colorReset, msg)
}

func logSuccess(msg string) {
	fmt.Printf("%s\u2713%s %s\n", colorGreen, colorReset, msg)
}

func logWarn(msg string) {
	fmt.Printf("%s\u26a0%s %s\n", colorYellow, colorReset, msg)
}

func logError(msg string) {
	fmt.Fprintf(os.Stderr, "%s\u2717%s %s\n", colorRed, colorReset, msg)
}

// Git helper functions
func checkGitRepo() error {
	cmd := exec.Command("git", "rev-parse", "--git-dir")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("not in a git repository")
	}
	return nil
}

func getRepoRoot() (string, error) {
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("failed to get repo root: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}

func branchExists(branchName string) bool {
	cmd := exec.Command("git", "show-ref", "--verify", "--quiet", "refs/heads/"+branchName)
	return cmd.Run() == nil
}

func listWorktrees() {
	fmt.Printf("%sGit Worktrees:%s\n\n", colorBlue, colorReset)

	cmd := exec.Command("git", "worktree", "list", "--porcelain")
	output, err := cmd.Output()
	if err != nil {
		logError("Failed to list worktrees")
		return
	}

	var currentPath, currentBranch, currentHead string

	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		line := scanner.Text()

		switch {
		case strings.HasPrefix(line, "worktree "):
			currentPath = strings.TrimPrefix(line, "worktree ")
		case strings.HasPrefix(line, "branch refs/heads/"):
			currentBranch = strings.TrimPrefix(line, "branch refs/heads/")
		case strings.HasPrefix(line, "HEAD "):
			currentHead = strings.TrimPrefix(line, "HEAD ")
		case line == "":
			// End of entry, print it
			if currentPath != "" {
				fmt.Printf("  %s\u2192%s %s\n", colorGreen, colorReset, currentPath)
				if currentBranch != "" {
					fmt.Printf("    Branch: %s%s%s\n", colorYellow, currentBranch, colorReset)
				}
				if currentHead != "" && len(currentHead) >= 8 {
					fmt.Printf("    HEAD: %s\n", currentHead[:8])
				}
				fmt.Println()
			}
			currentPath, currentBranch, currentHead = "", "", ""
		}
	}

	// Print last entry if exists
	if currentPath != "" {
		fmt.Printf("  %s\u2192%s %s\n", colorGreen, colorReset, currentPath)
		if currentBranch != "" {
			fmt.Printf("    Branch: %s%s%s\n", colorYellow, currentBranch, colorReset)
		}
		if currentHead != "" && len(currentHead) >= 8 {
			fmt.Printf("    HEAD: %s\n", currentHead[:8])
		}
	}
}

func installDependencies(worktreePath string, autoInstall bool) {
	if !autoInstall {
		return
	}

	logInfo("Checking for dependencies to install...")

	// Node.js projects
	if fileExists(filepath.Join(worktreePath, "package-lock.json")) {
		logInfo("Found package-lock.json, running npm ci...")
		runCommand(worktreePath, "npm", "ci")
		logSuccess("npm dependencies installed")
	} else if fileExists(filepath.Join(worktreePath, "package.json")) {
		logInfo("Found package.json, running npm install...")
		runCommand(worktreePath, "npm", "install")
		logSuccess("npm dependencies installed")
	} else if fileExists(filepath.Join(worktreePath, "yarn.lock")) {
		logInfo("Found yarn.lock, running yarn install...")
		runCommand(worktreePath, "yarn", "install")
		logSuccess("yarn dependencies installed")
	} else if fileExists(filepath.Join(worktreePath, "pnpm-lock.yaml")) {
		logInfo("Found pnpm-lock.yaml, running pnpm install...")
		runCommand(worktreePath, "pnpm", "install")
		logSuccess("pnpm dependencies installed")
	}

	// Python projects
	if fileExists(filepath.Join(worktreePath, "requirements.txt")) {
		logInfo("Found requirements.txt")
		venvPath := filepath.Join(worktreePath, ".venv")
		if dirExists(filepath.Join(worktreePath, "venv")) || dirExists(venvPath) {
			logWarn("Virtual environment exists, skipping pip install")
		} else {
			logInfo("Creating virtual environment and installing...")
			runCommand(worktreePath, "python3", "-m", "venv", ".venv")
			// Use the venv's pip
			pipPath := filepath.Join(venvPath, "bin", "pip")
			runCommand(worktreePath, pipPath, "install", "-r", "requirements.txt")
			logSuccess("Python dependencies installed in .venv")
		}
	} else if fileExists(filepath.Join(worktreePath, "pyproject.toml")) {
		logInfo("Found pyproject.toml")
		if commandExists("poetry") {
			runCommand(worktreePath, "poetry", "install")
			logSuccess("Poetry dependencies installed")
		} else if commandExists("pip") {
			runCommand(worktreePath, "pip", "install", "-e", ".")
			logSuccess("Package installed with pip")
		}
	}

	// Go projects
	if fileExists(filepath.Join(worktreePath, "go.mod")) {
		logInfo("Found go.mod, running go mod download...")
		runCommand(worktreePath, "go", "mod", "download")
		logSuccess("Go dependencies downloaded")
	}

	// Rust projects
	if fileExists(filepath.Join(worktreePath, "Cargo.toml")) {
		logInfo("Found Cargo.toml, running cargo fetch...")
		runCommand(worktreePath, "cargo", "fetch")
		logSuccess("Rust dependencies fetched")
	}
}

func cleanWorktree(config Config, featureName string) error {
	worktreePath := filepath.Join(config.WorktreeBase, featureName)

	// Convert to absolute path if relative
	if !filepath.IsAbs(worktreePath) {
		repoRoot, err := getRepoRoot()
		if err != nil {
			return err
		}
		worktreePath = filepath.Join(repoRoot, worktreePath)
	}

	if !dirExists(worktreePath) {
		return fmt.Errorf("worktree not found: %s", worktreePath)
	}

	logInfo(fmt.Sprintf("Removing worktree: %s", worktreePath))

	cmd := exec.Command("git", "worktree", "remove", worktreePath, "--force")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to remove worktree: %w", err)
	}

	logSuccess(fmt.Sprintf("Worktree removed: %s", worktreePath))

	// Ask about branch deletion
	fmt.Print("Delete the associated branch? [y/N] ")
	reader := bufio.NewReader(os.Stdin)
	response, _ := reader.ReadString('\n')
	response = strings.TrimSpace(strings.ToLower(response))

	if response == "y" || response == "yes" {
		prefixes := []string{"feature", "bugfix", "hotfix", "chore", "refactor"}
		var branch string

		for _, prefix := range prefixes {
			testBranch := fmt.Sprintf("%s/%s", prefix, featureName)
			if branchExists(testBranch) {
				branch = testBranch
				break
			}
		}

		if branch != "" {
			cmd := exec.Command("git", "branch", "-D", branch)
			if err := cmd.Run(); err != nil {
				logWarn(fmt.Sprintf("Failed to delete branch: %s", branch))
			} else {
				logSuccess(fmt.Sprintf("Branch deleted: %s", branch))
			}
		} else {
			logWarn("Could not find associated branch")
		}
	}

	return nil
}

func createWorktree(config Config, featureName string, claudeArgs []string) error {
	branchPrefix := prefix
	if branchPrefix == "" {
		branchPrefix = config.DefaultPrefix
	}
	branchName := fmt.Sprintf("%s/%s", branchPrefix, featureName)

	worktreePath := customDir
	if worktreePath == "" {
		worktreePath = filepath.Join(config.WorktreeBase, featureName)
	}

	// Convert to absolute path if relative
	if !filepath.IsAbs(worktreePath) {
		repoRoot, err := getRepoRoot()
		if err != nil {
			return err
		}
		worktreePath = filepath.Join(repoRoot, worktreePath)
	}

	// Check if worktree already exists
	if dirExists(worktreePath) {
		logWarn(fmt.Sprintf("Worktree already exists: %s", worktreePath))
		fmt.Print("Launch Claude Code in existing worktree? [Y/n] ")
		reader := bufio.NewReader(os.Stdin)
		response, _ := reader.ReadString('\n')
		response = strings.TrimSpace(strings.ToLower(response))

		if response != "n" && response != "no" {
			logInfo("Launching Claude Code in existing worktree...")
			return launchClaude(worktreePath, initialPrompt, claudeArgs)
		}
		return nil
	}

	// Create parent directory if needed
	if err := os.MkdirAll(filepath.Dir(worktreePath), 0755); err != nil {
		return fmt.Errorf("failed to create parent directory: %w", err)
	}

	if useExisting {
		// Use existing branch
		if !branchExists(branchName) {
			// Try without prefix
			if branchExists(featureName) {
				branchName = featureName
			} else {
				return fmt.Errorf("branch not found: %s or %s", branchName, featureName)
			}
		}

		logInfo(fmt.Sprintf("Creating worktree from existing branch: %s", branchName))
		cmd := exec.Command("git", "worktree", "add", worktreePath, branchName)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("failed to create worktree: %w", err)
		}
	} else {
		// Create new branch
		if branchExists(branchName) {
			return fmt.Errorf("branch already exists: %s (use -e/--existing to use the existing branch)", branchName)
		}

		logInfo(fmt.Sprintf("Creating new branch: %s", branchName))

		var cmd *exec.Cmd
		if baseBranch != "" {
			logInfo(fmt.Sprintf("Branching from: %s", baseBranch))
			cmd = exec.Command("git", "worktree", "add", "-b", branchName, worktreePath, baseBranch)
		} else {
			cmd = exec.Command("git", "worktree", "add", "-b", branchName, worktreePath)
		}

		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("failed to create worktree: %w", err)
		}
	}

	logSuccess(fmt.Sprintf("Worktree created: %s", worktreePath))
	logSuccess(fmt.Sprintf("Branch: %s", branchName))

	// Install dependencies
	installDependencies(worktreePath, config.AutoInstall)

	// Launch Claude Code
	fmt.Println()
	logSuccess("Ready! Launching Claude Code...")
	fmt.Printf("  %sWorktree:%s %s\n", colorBlue, colorReset, worktreePath)
	fmt.Printf("  %sBranch:%s   %s\n", colorBlue, colorReset, branchName)
	if len(claudeArgs) > 0 {
		fmt.Printf("  %sClaude args:%s %s\n", colorBlue, colorReset, strings.Join(claudeArgs, " "))
	}
	fmt.Println()

	return launchClaude(worktreePath, initialPrompt, claudeArgs)
}

func launchClaude(worktreePath, initialPrompt string, claudeArgs []string) error {
	// Build the argument list
	var args []string

	// Add passthrough args first
	args = append(args, claudeArgs...)

	// Add initial prompt if provided (as positional argument at the end)
	if initialPrompt != "" {
		args = append(args, initialPrompt)
	}

	cmd := exec.Command("claude", args...)
	cmd.Dir = worktreePath
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	return cmd.Run()
}

// Utility functions
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func runCommand(dir string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
