package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

var configureCmd = &cobra.Command{
	Use:   "configure",
	Short: "Interactively create or update the config file",
	Long: `Prompts for each required setting and saves them to the config file at:

  ` + configFilePath() + `

Environment variables always take precedence over the config file.
Run this command once to avoid setting env vars on every session.`,
	RunE: runConfigure,
}

func init() {
	rootCmd.AddCommand(configureCmd)
}

func runConfigure(cmd *cobra.Command, args []string) error {
	// Load existing config so we can show current values.
	existing, _ := loadConfigFile()
	if existing == nil {
		existing = &fileConfig{}
	}

	fmt.Println("Configure autobs")
	fmt.Printf("Settings will be saved to: %s\n", configFilePath())
	fmt.Println("Press Enter to keep the current value shown in [brackets].")

	cfg := &fileConfig{
		GitHubToken: prompt("GITHUB_TOKEN  (personal access token)", existing.GitHubToken, true),
		GitHubUser:  prompt("GITHUB_USER   (your GitHub username)", existing.GitHubUser, false),
		JiraURL:     prompt("JIRA_URL      (e.g. https://yourorg.atlassian.net)", existing.JiraURL, false),
		JiraUser:    prompt("JIRA_USER     (your Jira account email)", existing.JiraUser, false),
		JiraToken:   prompt("JIRA_TOKEN    (Jira API token)", existing.JiraToken, true),
	}

	// Copy over existing providers
	cfg.Providers = existing.Providers
	cfg.DefaultProvider = existing.DefaultProvider

	// Automatic migration of legacy fields if no providers exist
	if len(cfg.Providers) == 0 && existing.LLMProvider != "" {
		fmt.Println("\nMigrating legacy LLM configuration to a named provider 'default'...")
		cfg.Providers = append(cfg.Providers, ProviderConfig{
			Name:      "default",
			Type:      existing.LLMProvider,
			APIKey:    existing.LLMAPIKey,
			Model:     existing.LLMModel,
			AWSRegion: existing.AWSRegion,
			BaseURL:   existing.LLMBaseURL,
		})
		cfg.DefaultProvider = "default"
		
		// Clear legacy fields
		cfg.LLMProvider = ""
		cfg.LLMAPIKey = ""
		cfg.LLMModel = ""
		cfg.AWSRegion = ""
		cfg.LLMBaseURL = ""
	}

	fmt.Println("\n--- LLM Providers ---")
	if len(cfg.Providers) > 0 {
		fmt.Println("Configured providers:")
		for _, p := range cfg.Providers {
			def := ""
			if p.Name == cfg.DefaultProvider {
				def = " (default)"
			}
			fmt.Printf("  - %s [%s]%s\n", p.Name, p.Type, def)
		}
	} else {
		fmt.Println("No named providers configured.")
	}

	for {
		ans := promptChoice("\nAdd a new named LLM provider? [y/N]", "n", []string{"y", "n"})
		if strings.ToLower(ans) != "y" {
			break
		}

		name := prompt("Provider Name (e.g. work-openai, personal-gemini)", "", false)
		if name == "" {
			fmt.Println("Name cannot be empty.")
			continue
		}

		pType := promptChoice("LLM_PROVIDER  (openai/gemini/bedrock/openrouter/ollama)", "openai", []string{"openai", "gemini", "bedrock", "openrouter", "ollama"})
		p := ProviderConfig{
			Name: name,
			Type: pType,
		}

		switch pType {
		case "bedrock":
			p.AWSRegion = prompt("AWS_REGION    (e.g. us-east-1)", "", false)
			p.Model = prompt("LLM_MODEL     (e.g. anthropic.claude-3-5-sonnet-20241022-v2:0)", "", false)
			fmt.Println("  Note: AWS credentials are read from the standard chain (env vars or ~/.aws/credentials).")
		case "ollama":
			p.BaseURL = prompt("LLM_BASE_URL  (e.g. http://localhost:11434)", "http://localhost:11434", false)
			p.Model = prompt("LLM_MODEL     (e.g. llama3)", "", false)
		case "openai":
			p.APIKey = prompt("LLM_API_KEY   (API Key for OpenAI or local token if auth enabled, dummy key if local auth is disabled)", "", true)
			p.Model = prompt("LLM_MODEL     (optional, leave blank for default)", "", false)
			p.BaseURL = prompt("LLM_BASE_URL  (optional, e.g. http://localhost:1234/v1 for LM Studio)", "", false)
		default:
			p.APIKey = prompt("LLM_API_KEY   (API key for the chosen provider)", "", true)
			p.Model = prompt("LLM_MODEL     (optional, leave blank for default)", "", false)
		}

		cfg.Providers = append(cfg.Providers, p)
		
		if len(cfg.Providers) == 1 {
			cfg.DefaultProvider = p.Name
		} else {
			makeDef := promptChoice("Make this the default provider? [y/N]", "n", []string{"y", "n"})
			if strings.ToLower(makeDef) == "y" {
				cfg.DefaultProvider = p.Name
			}
		}
	}

	if len(cfg.Providers) > 1 {
		fmt.Println()
		var names []string
		for _, p := range cfg.Providers {
			names = append(names, p.Name)
		}
		defAns := promptChoice("Which provider should be the default?", cfg.DefaultProvider, names)
		if defAns != "" {
			cfg.DefaultProvider = defAns
		}
	}

	if err := saveConfigFile(cfg); err != nil {
		return fmt.Errorf("saving config: %w", err)
	}

	fmt.Printf("\nConfig saved to %s\n", configFilePath())
	return nil
}

func prompt(label, current string, secret bool) string {
	display := current
	if secret && current != "" {
		display = mask(current)
	}

	if display != "" {
		fmt.Printf("  %s [%s]: ", label, display)
	} else {
		fmt.Printf("  %s: ", label)
	}

	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(input)

	if input == "" {
		return current
	}
	return input
}

func promptChoice(label, current string, choices []string) string {
	for {
		val := prompt(fmt.Sprintf("%s (%s)", label, strings.Join(choices, "/")), current, false)
		if val == "" {
			return current
		}
		for _, c := range choices {
			if strings.ToLower(val) == strings.ToLower(c) {
				return c
			}
		}
		fmt.Printf("  Invalid choice. Must be one of: %s\n", strings.Join(choices, ", "))
	}
}

func mask(s string) string {
	if len(s) <= 4 {
		return "****"
	}
	return s[:4] + strings.Repeat("*", len(s)-4)
}
