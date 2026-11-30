package cmd

import (
	"fmt"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	iface "github.com/kamui-project/kamui-cli/internal/service/interface"
	"github.com/spf13/cobra"
)

// AppsCommand represents the apps command group
type AppsCommand struct {
	root *RootCommand
	cmd  *cobra.Command

	// Subcommands
	createCmd *AppsCreateCommand
	listCmd   *AppsListCommand
	deleteCmd *AppsDeleteCommand
}

// NewAppsCommand creates a new apps command
func NewAppsCommand(root *RootCommand) *AppsCommand {
	a := &AppsCommand{
		root: root,
	}

	a.cmd = &cobra.Command{
		Use:   "apps",
		Short: "Manage Kamui applications",
		Long: `Manage your Kamui applications.

Applications are deployable units within a project. They can be web servers,
APIs, or any other containerized applications.`,
	}

	// Initialize subcommands
	a.createCmd = NewAppsCreateCommand(a)
	a.listCmd = NewAppsListCommand(a)
	a.deleteCmd = NewAppsDeleteCommand(a)

	// Add subcommands
	a.cmd.AddCommand(a.createCmd.Command())
	a.cmd.AddCommand(a.listCmd.Command())
	a.cmd.AddCommand(newBuildEnvCommand(a))
	a.cmd.AddCommand(a.deleteCmd.Command())

	return a
}

// Command returns the underlying cobra command
func (a *AppsCommand) Command() *cobra.Command {
	return a.cmd
}

// Root returns the parent root command
func (a *AppsCommand) Root() *RootCommand {
	return a.root
}

// AppsCreateCommand represents the apps create command
type AppsCreateCommand struct {
	parent *AppsCommand
	cmd    *cobra.Command

	name                string
	appType             string
	language            string
	deployType          string
	owner               string
	ownerType           string
	repo                string
	branch              string
	directory           string
	startCommand        string
	setupCommand        string
	preCommand          string
	healthCheckEndpoint string
	replicas            int
	appSpecType         string
	databaseID          string
	envVars             []string
	buildEnv            []string
	nonInteractive      bool
}

// NewAppsCreateCommand creates a new apps create command
func NewAppsCreateCommand(parent *AppsCommand) *AppsCreateCommand {
	c := &AppsCreateCommand{
		parent: parent,
	}

	c.cmd = &cobra.Command{
		Use:   "create",
		Short: "Create a new application",
		Long: `Create a new application with an interactive wizard.

This command will guide you through the process of creating a new application,
including selecting a project, configuring the deployment source, and setting
up the build and start commands.

You can specify the project by name or ID using the --project flag.

Examples:
  kamui apps create
  kamui apps create --project my-project
  kamui apps create -p 5f809f2f-0787-40ca-9a43-a3a59edb5400`,
		RunE: c.Run,
	}

	c.cmd.Flags().StringP("project", "p", "", "Project name or ID")
	c.cmd.Flags().StringVar(&c.name, "name", "", "App name")
	c.cmd.Flags().StringVar(&c.appType, "type", "", "App type: dynamic")
	c.cmd.Flags().StringVar(&c.language, "language", "", "Language type: node, go, python")
	c.cmd.Flags().StringVar(&c.deployType, "deploy-type", "", "Deploy type: github or docker_hub")
	c.cmd.Flags().StringVar(&c.owner, "owner", "", "GitHub organization/user name")
	c.cmd.Flags().StringVar(&c.ownerType, "owner-type", "", "GitHub owner type: Organization or User")
	c.cmd.Flags().StringVar(&c.repo, "repo", "", "GitHub repository name")
	c.cmd.Flags().StringVar(&c.branch, "branch", "", "GitHub repository branch")
	c.cmd.Flags().StringVar(&c.directory, "directory", "", "Repository subdirectory")
	c.cmd.Flags().StringVar(&c.startCommand, "start-command", "", "Application start command")
	c.cmd.Flags().StringVar(&c.setupCommand, "setup-command", "", "Build/setup command")
	c.cmd.Flags().StringVar(&c.preCommand, "pre-command", "", "Pre-deploy command")
	c.cmd.Flags().StringVar(&c.healthCheckEndpoint, "health-check", "", "Health check endpoint")
	c.cmd.Flags().IntVar(&c.replicas, "replicas", 0, "Replica count")
	c.cmd.Flags().StringVar(&c.appSpecType, "app-spec", "", "App spec type: nano, small, medium, large")
	c.cmd.Flags().StringVar(&c.databaseID, "database-id", "", "Database ID to attach")
	c.cmd.Flags().StringArrayVar(&c.envVars, "env", nil, "Environment variable KEY=VALUE (repeatable)")
	c.cmd.Flags().StringArrayVar(&c.buildEnv, "build-env", nil, "Build-time access for a registered --env key, KEY=true|false (repeatable; defaults to false)")
	c.cmd.Flags().BoolVar(&c.nonInteractive, "non-interactive", false, "Fail instead of prompting when required flags are missing")

	return c
}

// Command returns the underlying cobra command
func (c *AppsCreateCommand) Command() *cobra.Command {
	return c.cmd
}

// Run executes the apps create command with interactive wizard
func (c *AppsCreateCommand) Run(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()

	projectService := c.parent.Root().Container().ProjectService()
	appService := c.parent.Root().Container().AppService()

	// Fetch all projects
	projects, err := projectService.ListProjects(ctx)
	if err != nil {
		return fmt.Errorf("failed to fetch projects: %w", err)
	}

	if len(projects) == 0 {
		return fmt.Errorf("no projects found. Create a project first with: kamui projects create")
	}

	// Step 1: Select project (by flag or interactive)
	var project iface.Project

	projectFlag, _ := cmd.Flags().GetString("project")
	if c.hasCreateFlags() || c.nonInteractive {
		if projectFlag == "" {
			return fmt.Errorf("--project is required in non-interactive app creation")
		}
		// Find project by name or ID
		var found bool
		for _, p := range projects {
			if p.ID == projectFlag || p.Name == projectFlag {
				project = p
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("project not found: %s\n\nUse 'kamui projects list' to see available projects", projectFlag)
		}
		return c.createDynamicAppWithFlags(cmd, project, appService)
	}

	if projectFlag != "" {
		// Find project by name or ID
		var found bool
		for _, p := range projects {
			if p.ID == projectFlag || p.Name == projectFlag {
				project = p
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("project not found: %s\n\nUse 'kamui projects list' to see available projects", projectFlag)
		}
		fmt.Printf("Using project: %s\n", project.Name)
	} else {
		// Interactive selection
		projectOptions := make([]string, len(projects))
		projectMap := make(map[string]iface.Project)
		for i, p := range projects {
			label := fmt.Sprintf("%s (%s)", p.Name, p.ID[:8])
			projectOptions[i] = label
			projectMap[label] = p
		}

		var selectedProject string
		if err := survey.AskOne(&survey.Select{
			Message: "Select project:",
			Options: projectOptions,
		}, &selectedProject); err != nil {
			return err
		}

		project = projectMap[selectedProject]
	}

	// Step 2: App type selection
	appTypes := []string{"Dynamic app", "Static app (GitHub)"}
	var selectedAppType string
	if err := survey.AskOne(&survey.Select{
		Message: "App type:",
		Options: appTypes,
	}, &selectedAppType); err != nil {
		return err
	}

	// Branch based on app type
	switch selectedAppType {
	case "Static app (GitHub)":
		return c.createStaticAppGitHub(cmd, project, appService)
	default:
		return c.createDynamicApp(cmd, project, appService)
	}
}

func (c *AppsCreateCommand) hasCreateFlags() bool {
	return c.name != "" ||
		c.appType != "" ||
		c.language != "" ||
		c.deployType != "" ||
		c.owner != "" ||
		c.ownerType != "" ||
		c.repo != "" ||
		c.branch != "" ||
		c.directory != "" ||
		c.startCommand != "" ||
		c.setupCommand != "" ||
		c.preCommand != "" ||
		c.healthCheckEndpoint != "" ||
		c.replicas != 0 ||
		c.appSpecType != "" ||
		c.databaseID != "" ||
		len(c.envVars) > 0 || len(c.buildEnv) > 0
}

func (c *AppsCreateCommand) createDynamicAppWithFlags(cmd *cobra.Command, project iface.Project, appService iface.AppService) error {
	ctx := cmd.Context()

	appType := c.appType
	if appType == "" {
		appType = "dynamic"
	}
	if appType != "dynamic" {
		return fmt.Errorf("--type currently supports dynamic for non-interactive app creation")
	}
	if c.name == "" {
		return fmt.Errorf("--name is required in non-interactive app creation")
	}
	if c.language == "" {
		return fmt.Errorf("--language is required in non-interactive app creation")
	}
	if c.language != "node" && c.language != "go" && c.language != "python" {
		return fmt.Errorf("--language must be node, go, or python")
	}
	if c.startCommand == "" {
		return fmt.Errorf("--start-command is required in non-interactive app creation")
	}

	deployType := c.deployType
	if deployType == "" {
		deployType = "github"
	}
	if deployType != "github" && deployType != "docker_hub" {
		return fmt.Errorf("--deploy-type must be github or docker_hub")
	}
	if deployType == "github" {
		if c.owner == "" {
			return fmt.Errorf("--owner is required when --deploy-type=github")
		}
		if c.ownerType == "" {
			return fmt.Errorf("--owner-type is required when --deploy-type=github")
		}
		if c.ownerType != "Organization" && c.ownerType != "User" {
			return fmt.Errorf("--owner-type must be Organization or User")
		}
		if c.repo == "" {
			return fmt.Errorf("--repo is required when --deploy-type=github")
		}
	}

	branch := c.branch
	if branch == "" {
		branch = "main"
	}
	replicas := c.replicas
	if replicas < 1 {
		replicas = 1
	}
	appSpecType := c.appSpecType
	if appSpecType == "" {
		appSpecType = "nano"
	}
	switch appSpecType {
	case "nano", "small", "medium", "large":
	default:
		return fmt.Errorf("--app-spec must be nano, small, medium, or large")
	}
	healthCheckEndpoint := c.healthCheckEndpoint
	if healthCheckEndpoint == "" {
		healthCheckEndpoint = "/health"
	}

	envVars, err := parseEnvVars(c.envVars)
	if err != nil {
		return err
	}

	buildFlags, err := parseBuildFlags(c.buildEnv)
	if err != nil {
		return err
	}
	if len(buildFlags) > 0 && deployType != "github" {
		return fmt.Errorf("--build-env requires a GitHub app")
	}
	for key := range buildFlags {
		if _, ok := envVars[key]; !ok {
			return fmt.Errorf("--build-env requires a matching --env key")
		}
	}
	fmt.Printf("Using project: %s\n", project.Name)
	fmt.Println("\nCreating application...")

	input := &iface.CreateAppInput{
		ProjectID:       project.ID,
		AppName:         c.name,
		Language:        c.language,
		DeployType:      deployType,
		Owner:           c.owner,
		OwnerType:       c.ownerType,
		Repository:      c.repo,
		Branch:          branch,
		Directory:       c.directory,
		StartCommand:    c.startCommand,
		SetupCommand:    c.setupCommand,
		PreCommand:      c.preCommand,
		HealthCheckPath: healthCheckEndpoint,
		Replicas:        replicas,
		AppSpecType:     appSpecType,
		EnvVars:         envVars,
		BuildEnvVars:    buildFlags,
		DatabaseID:      c.databaseID,
	}

	result, err := appService.CreateApp(ctx, input)
	if err != nil {
		return err
	}

	fmt.Printf("\n✓ App \"%s\" created successfully!\n", result.Name)
	fmt.Printf("  ID: %s\n", result.ID)
	fmt.Println("\n  Note: Deployment is in progress. Check status with:")
	fmt.Printf("  kamui apps list -p %s\n", project.ID)

	return nil
}

func parseEnvVars(values []string) (map[string]string, error) {
	envVars := make(map[string]string)
	for _, value := range values {
		key, val, ok := strings.Cut(value, "=")
		if !ok || key == "" {
			return nil, fmt.Errorf("--env must be in KEY=VALUE format")
		}
		envVars[key] = val
	}
	return envVars, nil
}

// createDynamicApp handles the creation of a dynamic app
func (c *AppsCreateCommand) createDynamicApp(cmd *cobra.Command, project iface.Project, appService iface.AppService) error {
	ctx := cmd.Context()

	// Step 2: App name
	var appName string
	if err := survey.AskOne(&survey.Input{
		Message: "App name:",
	}, &appName, survey.WithValidator(survey.Required)); err != nil {
		return err
	}

	// Step 3: Language
	languages := []string{"Node.js", "Go", "Python"}
	languageMap := map[string]string{
		"Node.js": "node",
		"Go":      "go",
		"Python":  "python",
	}

	var selectedLanguage string
	if err := survey.AskOne(&survey.Select{
		Message: "Language:",
		Options: languages,
	}, &selectedLanguage); err != nil {
		return err
	}

	language := languageMap[selectedLanguage]

	// Step 4: Deploy type
	deployTypes := []string{"GitHub repository", "Docker Hub"}
	deployTypeMap := map[string]string{
		"GitHub repository": "github",
		"Docker Hub":        "docker_hub",
	}

	var selectedDeployType string
	if err := survey.AskOne(&survey.Select{
		Message: "Deploy from:",
		Options: deployTypes,
	}, &selectedDeployType); err != nil {
		return err
	}

	deployType := deployTypeMap[selectedDeployType]

	var owner, ownerType, repo, branch string

	if deployType == "github" {
		// Fetch GitHub installations
		fmt.Println("\nFetching GitHub repositories...")
		installations, err := appService.GetInstallations(ctx)
		if err != nil {
			return fmt.Errorf("failed to fetch GitHub repositories: %w", err)
		}

		if len(installations) == 0 {
			return fmt.Errorf("no GitHub repositories found. Please connect your GitHub account first")
		}

		// Build repository options
		repoOptions := make([]string, len(installations))
		repoMap := make(map[string]iface.Installation)
		for i, inst := range installations {
			label := fmt.Sprintf("%s/%s", inst.Owner, inst.Repository)
			repoOptions[i] = label
			repoMap[label] = inst
		}

		var selectedRepo string
		if err := survey.AskOne(&survey.Select{
			Message: "Select repository:",
			Options: repoOptions,
		}, &selectedRepo); err != nil {
			return err
		}

		installation := repoMap[selectedRepo]
		owner = installation.Owner
		ownerType = installation.OwnerType
		repo = installation.Repository

		// Fetch branches
		fmt.Println("\nFetching branches...")
		branches, err := appService.GetBranches(ctx, owner, repo)
		if err != nil {
			return fmt.Errorf("failed to fetch branches: %w", err)
		}

		if len(branches) == 0 {
			// Default to main if no branches found
			branch = "main"
		} else {
			branchOptions := make([]string, len(branches))
			for i, b := range branches {
				branchOptions[i] = b.Name
			}

			// Try to default to main or master
			defaultBranch := ""
			for _, b := range branchOptions {
				if b == "main" || b == "master" {
					defaultBranch = b
					break
				}
			}

			if err := survey.AskOne(&survey.Select{
				Message: "Select branch:",
				Options: branchOptions,
				Default: defaultBranch,
			}, &branch); err != nil {
				return err
			}
		}
	}

	// Step 5: Directory (for monorepos)
	var directory string
	if deployType == "github" {
		if err := survey.AskOne(&survey.Input{
			Message: "Directory (for monorepos, leave empty for root):",
			Default: "",
		}, &directory); err != nil {
			return err
		}
	}

	// Step 6: Commands
	var startCommand string
	if err := survey.AskOne(&survey.Input{
		Message: "Start command:",
	}, &startCommand, survey.WithValidator(survey.Required)); err != nil {
		return err
	}

	var setupCommand string
	if err := survey.AskOne(&survey.Input{
		Message: "Setup command:",
	}, &setupCommand); err != nil {
		return err
	}

	var preCommand string
	if err := survey.AskOne(&survey.Input{
		Message: "Pre-deploy command:",
	}, &preCommand); err != nil {
		return err
	}

	// Step 7: Health check endpoint
	var healthCheckPath string
	if err := survey.AskOne(&survey.Input{
		Message: "Health check endpoint:",
		Default: "/health",
	}, &healthCheckPath); err != nil {
		return err
	}

	// Step 8: Replicas
	var replicasStr string
	if err := survey.AskOne(&survey.Input{
		Message: "Replicas:",
		Default: "1",
	}, &replicasStr); err != nil {
		return err
	}

	var replicas int
	fmt.Sscanf(replicasStr, "%d", &replicas)
	if replicas < 1 {
		replicas = 1
	}

	// Step 9: Environment variables
	envVars := make(map[string]string)
	buildFlags := make(map[string]bool)
	var addEnvVars bool
	if err := survey.AskOne(&survey.Confirm{
		Message: "Add environment variables?",
		Default: false,
	}, &addEnvVars); err != nil {
		return err
	}

	if addEnvVars {
		for {
			var envKey string
			if err := survey.AskOne(&survey.Input{
				Message: "Environment variable name (empty to finish):",
			}, &envKey); err != nil {
				return err
			}

			if envKey == "" {
				break
			}

			var envValue string
			if err := survey.AskOne(&survey.Input{
				Message: fmt.Sprintf("Value for %s:", envKey),
			}, &envValue); err != nil {
				return err
			}

			envVars[envKey] = envValue
			if deployType == "github" {
				var allow bool
				if err := survey.AskOne(&survey.Confirm{Message: fmt.Sprintf("Allow setup and build code to use %s?", envKey), Default: false}, &allow); err != nil {
					return err
				}
				buildFlags[envKey] = allow
			}
		}
	}

	// Step 10: Database (if available in project)
	var databaseID string
	if len(project.Databases) > 0 {
		var useDatabase bool
		if err := survey.AskOne(&survey.Confirm{
			Message: "Connect to a database?",
			Default: false,
		}, &useDatabase); err != nil {
			return err
		}

		if useDatabase {
			dbOptions := make([]string, len(project.Databases)+1)
			dbOptions[0] = "(none)"
			dbMap := make(map[string]string)
			for i, db := range project.Databases {
				label := db.Name
				if label == "" {
					label = db.ID
				}
				dbOptions[i+1] = label
				dbMap[label] = db.ID
			}

			var selectedDB string
			if err := survey.AskOne(&survey.Select{
				Message: "Select database:",
				Options: dbOptions,
			}, &selectedDB); err != nil {
				return err
			}

			if selectedDB != "(none)" {
				databaseID = dbMap[selectedDB]
			}
		}
	}

	// Create the app
	fmt.Println("\nCreating application...")

	input := &iface.CreateAppInput{
		ProjectID:       project.ID,
		AppName:         appName,
		Language:        language,
		DeployType:      deployType,
		Owner:           owner,
		OwnerType:       ownerType,
		Repository:      repo,
		Branch:          branch,
		Directory:       directory,
		StartCommand:    startCommand,
		SetupCommand:    setupCommand,
		PreCommand:      preCommand,
		HealthCheckPath: healthCheckPath,
		Replicas:        replicas,
		EnvVars:         envVars,
		BuildEnvVars:    buildFlags,
		DatabaseID:      databaseID,
	}

	result, err := appService.CreateApp(ctx, input)
	if err != nil {
		return err
	}

	fmt.Printf("\n✓ App \"%s\" created successfully!\n", result.Name)
	fmt.Printf("  ID: %s\n", result.ID)
	fmt.Println("\n  Note: Deployment is in progress. Check status with:")
	fmt.Printf("  kamui apps list -p %s\n", project.ID)

	return nil
}

// createStaticAppGitHub handles the creation of a static app from GitHub
func (c *AppsCreateCommand) createStaticAppGitHub(cmd *cobra.Command, project iface.Project, appService iface.AppService) error {
	ctx := cmd.Context()

	// App name
	var appName string
	if err := survey.AskOne(&survey.Input{
		Message: "App name:",
	}, &appName, survey.WithValidator(survey.Required)); err != nil {
		return err
	}

	// Fetch GitHub installations
	fmt.Println("\nFetching GitHub repositories...")
	installations, err := appService.GetInstallations(ctx)
	if err != nil {
		return fmt.Errorf("failed to fetch GitHub repositories: %w", err)
	}

	if len(installations) == 0 {
		return fmt.Errorf("no GitHub repositories found. Please connect your GitHub account first")
	}

	// Build repository options
	repoOptions := make([]string, len(installations))
	repoMap := make(map[string]iface.Installation)
	for i, inst := range installations {
		label := fmt.Sprintf("%s/%s", inst.Owner, inst.Repository)
		repoOptions[i] = label
		repoMap[label] = inst
	}

	var selectedRepo string
	if err := survey.AskOne(&survey.Select{
		Message: "Select repository:",
		Options: repoOptions,
	}, &selectedRepo); err != nil {
		return err
	}

	installation := repoMap[selectedRepo]
	owner := installation.Owner
	ownerType := installation.OwnerType
	repo := installation.Repository

	// Fetch branches
	fmt.Println("\nFetching branches...")
	branches, err := appService.GetBranches(ctx, owner, repo)
	if err != nil {
		return fmt.Errorf("failed to fetch branches: %w", err)
	}

	var branch string
	if len(branches) == 0 {
		branch = "main"
	} else {
		branchOptions := make([]string, len(branches))
		for i, b := range branches {
			branchOptions[i] = b.Name
		}

		defaultBranch := ""
		for _, b := range branchOptions {
			if b == "main" || b == "master" {
				defaultBranch = b
				break
			}
		}

		if err := survey.AskOne(&survey.Select{
			Message: "Select branch:",
			Options: branchOptions,
			Default: defaultBranch,
		}, &branch); err != nil {
			return err
		}
	}

	// Directory (for monorepos)
	var directory string
	if err := survey.AskOne(&survey.Input{
		Message: "Directory (for monorepos, leave empty for root):",
		Default: "",
	}, &directory); err != nil {
		return err
	}

	// App spec type - Free plan is limited to nano
	var appSpecType string
	if project.PlanType == "free" {
		appSpecType = "nano"
		fmt.Println("App spec: nano (Free plan)")
	} else {
		specTypes := []string{"Nano", "Small", "Medium", "Large"}
		specTypeMap := map[string]string{
			"Nano":   "nano",
			"Small":  "small",
			"Medium": "medium",
			"Large":  "large",
		}

		var selectedSpecType string
		if err := survey.AskOne(&survey.Select{
			Message: "App spec (resource size):",
			Options: specTypes,
			Default: "Nano",
		}, &selectedSpecType); err != nil {
			return err
		}
		appSpecType = specTypeMap[selectedSpecType]
	}

	// Replicas
	var replicasStr string
	if err := survey.AskOne(&survey.Input{
		Message: "Replicas:",
		Default: "1",
	}, &replicasStr); err != nil {
		return err
	}

	var replicas int
	fmt.Sscanf(replicasStr, "%d", &replicas)
	if replicas < 1 {
		replicas = 1
	}

	// Create the static app
	fmt.Println("\nCreating static application...")

	input := &iface.CreateStaticAppInput{
		ProjectID:        project.ID,
		AppName:          appName,
		Replicas:         replicas,
		AppSpecType:      appSpecType,
		DeployType:       "github",
		OrganizationName: owner,
		OwnerType:        ownerType,
		RepositoryName:   repo,
		RepositoryBranch: branch,
		Directory:        directory,
	}

	result, err := appService.CreateStaticApp(ctx, input)
	if err != nil {
		return err
	}

	fmt.Printf("\n✓ Static app \"%s\" created successfully!\n", result.Name)
	fmt.Printf("  ID: %s\n", result.ID)
	fmt.Println("\n  Note: Deployment is in progress. Check status with:")
	fmt.Printf("  kamui apps list -p %s\n", project.ID)

	return nil
}

// AppsListCommand represents the apps list command
type AppsListCommand struct {
	parent *AppsCommand
	cmd    *cobra.Command
}

// NewAppsListCommand creates a new apps list command
func NewAppsListCommand(parent *AppsCommand) *AppsListCommand {
	l := &AppsListCommand{
		parent: parent,
	}

	l.cmd = &cobra.Command{
		Use:   "list",
		Short: "List all applications in a project",
		Long: `List all applications in a project.

You can specify the project by name or ID using the --project flag.

Examples:
  kamui apps list --project my-project
  kamui apps list -p my-project`,
		RunE: l.Run,
	}

	l.cmd.Flags().StringP("project", "p", "", "Project name or ID (required)")
	l.cmd.MarkFlagRequired("project")

	return l
}

// Command returns the underlying cobra command
func (l *AppsListCommand) Command() *cobra.Command {
	return l.cmd
}

// Run executes the apps list command
func (l *AppsListCommand) Run(cmd *cobra.Command, args []string) error {
	nameOrID, _ := cmd.Flags().GetString("project")
	ctx := cmd.Context()

	projectService := l.parent.Root().Container().ProjectService()

	// Fetch all projects to find by name or ID
	projects, err := projectService.ListProjects(ctx)
	if err != nil {
		return fmt.Errorf("failed to fetch projects: %w", err)
	}

	// Find matching project
	var project *iface.Project
	for i := range projects {
		p := &projects[i]
		if p.ID == nameOrID || p.Name == nameOrID {
			project = p
			break
		}
	}

	if project == nil {
		return fmt.Errorf("project not found: %s\n\nUse 'kamui projects list' to see available projects", nameOrID)
	}

	apps := project.Apps

	if len(apps) == 0 {
		fmt.Printf("No apps found in project \"%s\".\n", project.Name)
		fmt.Println("\nCreate a new app with: kamui apps create")
		return nil
	}

	appService := l.parent.Root().Container().AppService()

	// Print apps
	fmt.Printf("Apps in project \"%s\" (%s):\n\n", project.Name, project.ID)
	for _, app := range apps {
		status := "unknown"
		if app.Status != nil {
			if app.Status.StatusRunning > 0 {
				status = "running"
			} else if app.Status.StatusError > 0 {
				status = "error"
			} else if app.Status.StatusStopped > 0 {
				status = "stopped"
			}
		}

		// Fetch app detail to get display name
		name := app.Name
		var url string
		appDetail, err := appService.GetApp(ctx, app.ID)
		if err == nil && appDetail.DisplayName != "" {
			name = appDetail.DisplayName
			url = appDetail.URL
			// Update status from detail if available
			if appDetail.Status != nil {
				if appDetail.Status.StatusRunning > 0 {
					status = "running"
				} else if appDetail.Status.StatusError > 0 {
					status = "error"
				} else if appDetail.Status.StatusStopped > 0 {
					status = "stopped"
				}
			}
		}
		if name == "" {
			name = "(unnamed)"
		}

		fmt.Printf("  • %s\n", name)
		fmt.Printf("    ID: %s\n", app.ID)
		fmt.Printf("    Status: %s\n", status)
		if url != "" {
			fmt.Printf("    URL: %s\n", url)
		}
		fmt.Println()
	}

	return nil
}

// truncateString truncates a string to a maximum length
func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// Helper to check if a string contains a substring (case-insensitive)
func containsIgnoreCase(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}

// AppsDeleteCommand represents the apps delete command
type AppsDeleteCommand struct {
	parent *AppsCommand
	cmd    *cobra.Command
}

// NewAppsDeleteCommand creates a new apps delete command
func NewAppsDeleteCommand(parent *AppsCommand) *AppsDeleteCommand {
	d := &AppsDeleteCommand{
		parent: parent,
	}

	d.cmd = &cobra.Command{
		Use:   "delete <app-name-or-id>",
		Short: "Delete an application",
		Long: `Delete an application and all its resources.

You can specify the app by name or ID. The command will search for
a matching app across all your projects.

WARNING: This action is irreversible. The application and all associated
Kubernetes resources will be permanently deleted.

Examples:
  kamui apps delete my-api
  kamui apps delete 5f809f2f-0787-40ca-9a43-a3a59edb5400`,
		Args: cobra.ExactArgs(1),
		RunE: d.Run,
	}

	d.cmd.Flags().BoolP("yes", "y", false, "Skip confirmation prompt")

	return d
}

// Command returns the underlying cobra command
func (d *AppsDeleteCommand) Command() *cobra.Command {
	return d.cmd
}

// appMatch represents a matched app for deletion
type appMatch struct {
	AppID       string
	ProjectName string
	ProjectID   string
	DisplayName string
	AppName     string
}

// Run executes the apps delete command
func (d *AppsDeleteCommand) Run(cmd *cobra.Command, args []string) error {
	skipConfirm, _ := cmd.Flags().GetBool("yes")
	if !skipConfirm && !isStdinTTY() {
		return fmt.Errorf("application deletion requires --yes when stdin is not a terminal")
	}

	nameOrID := args[0]
	ctx := cmd.Context()

	projectService := d.parent.Root().Container().ProjectService()
	appService := d.parent.Root().Container().AppService()

	// Fetch all projects to find the app by name or ID
	projects, err := projectService.ListProjects(ctx)
	if err != nil {
		return fmt.Errorf("failed to fetch projects: %w", err)
	}

	// First, check for exact ID match
	var exactIDMatch *appMatch
	for i := range projects {
		p := &projects[i]
		for j := range p.Apps {
			app := &p.Apps[j]
			if app.ID == nameOrID {
				exactIDMatch = &appMatch{
					AppID:       app.ID,
					ProjectName: p.Name,
					ProjectID:   p.ID,
					AppName:     app.Name,
				}
				break
			}
		}
		if exactIDMatch != nil {
			break
		}
	}

	var foundAppID string
	var foundProjectName string
	var appName string

	if exactIDMatch != nil {
		// Exact ID match - use it
		foundAppID = exactIDMatch.AppID
		foundProjectName = exactIDMatch.ProjectName
	} else {
		// Search by name - collect all matches
		var matches []appMatch

		for i := range projects {
			p := &projects[i]
			for j := range p.Apps {
				app := &p.Apps[j]
				// Check by app_name - exact or prefix match
				if app.Name == nameOrID || strings.HasPrefix(app.Name, nameOrID) {
					matches = append(matches, appMatch{
						AppID:       app.ID,
						ProjectName: p.Name,
						ProjectID:   p.ID,
						AppName:     app.Name,
					})
				}
			}
		}

		// Also check by display_name (need to fetch each app's detail)
		// Only do this if no matches found by app_name
		if len(matches) == 0 {
			for i := range projects {
				p := &projects[i]
				for j := range p.Apps {
					app := &p.Apps[j]
					detail, err := appService.GetApp(ctx, app.ID)
					if err == nil && detail.DisplayName == nameOrID {
						matches = append(matches, appMatch{
							AppID:       app.ID,
							ProjectName: p.Name,
							ProjectID:   p.ID,
							AppName:     app.Name,
							DisplayName: detail.DisplayName,
						})
					}
				}
			}
		}

		if len(matches) == 0 {
			return fmt.Errorf("app not found: %s\n\nUse 'kamui apps list -p <project>' to see available apps", nameOrID)
		}

		if len(matches) > 1 {
			// Multiple matches - show them and ask to specify by ID
			fmt.Printf("\nMultiple apps found matching \"%s\":\n\n", nameOrID)
			for _, m := range matches {
				displayName := m.DisplayName
				if displayName == "" {
					// Fetch display name
					detail, err := appService.GetApp(ctx, m.AppID)
					if err == nil && detail.DisplayName != "" {
						displayName = detail.DisplayName
					} else {
						displayName = m.AppName
					}
				}
				fmt.Printf("  • %s\n", displayName)
				fmt.Printf("    ID: %s\n", m.AppID)
				fmt.Printf("    Project: %s\n", m.ProjectName)
				fmt.Println()
			}
			return fmt.Errorf("please specify the app by ID to avoid ambiguity")
		}

		// Single match
		foundAppID = matches[0].AppID
		foundProjectName = matches[0].ProjectName
	}

	// Fetch full app details using the app API
	appDetail, err := appService.GetApp(ctx, foundAppID)
	if err != nil {
		return fmt.Errorf("failed to fetch app details: %w", err)
	}

	appName = appDetail.DisplayName
	if appName == "" {
		appName = foundAppID
	}

	if !skipConfirm {
		// Show warning
		fmt.Printf("\n⚠️  WARNING: You are about to delete the following app:\n\n")
		fmt.Printf("  Name:    %s\n", appName)
		fmt.Printf("  ID:      %s\n", foundAppID)
		fmt.Printf("  Type:    %s\n", appDetail.AppType)
		fmt.Printf("  Project: %s\n", foundProjectName)
		if appDetail.URL != "" {
			fmt.Printf("  URL:     %s\n", appDetail.URL)
		}
		fmt.Println("\n  This action is IRREVERSIBLE. The app will be permanently deleted.")

		// Confirmation prompt
		var confirm bool
		if err := survey.AskOne(&survey.Confirm{
			Message: fmt.Sprintf("Are you sure you want to delete app \"%s\"?", appName),
			Default: false,
		}, &confirm); err != nil {
			return err
		}

		if !confirm {
			fmt.Println("Cancelled.")
			return nil
		}
	}

	fmt.Println("\nDeleting app...")

	if err := appService.DeleteApp(ctx, foundAppID); err != nil {
		return err
	}

	fmt.Printf("\n✓ App \"%s\" deleted successfully.\n", appName)

	return nil
}
