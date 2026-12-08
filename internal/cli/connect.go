package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/config"
)

func chooseProvider(cfg *config.Config, o *authOptions, interactive bool) (config.Provider, error) {
	if o.provider == "" {
		o.provider = cfg.Provider
		if interactive {
			id, err := pickProvider("Choose an AI provider", cfg)
			if err != nil {
				return config.Provider{}, err
			}
			o.provider = id
		}
	}
	provider, ok := config.ProviderByID(o.provider)
	if !ok {
		return config.Provider{}, unknownProvider(o.provider)
	}
	return provider, nil
}

func chooseBaseURL(o *authOptions, provider config.Provider, saved config.ProviderConfig, interactive bool) error {
	if o.baseURL != "" {
		return config.CheckBaseURL(o.baseURL)
	}
	o.baseURL = saved.BaseURL
	if provider.AskURL && interactive {
		suggested := saved.BaseURL
		if suggested == "" {
			suggested = provider.BaseURL
		}
		var choices []choice
		if suggested != "" {
			choices = []choice{{suggested, suggested}}
		}
		// The picker, not readLine: readLine keeps reading stdin in the
		// background and would swallow the key and the chat that follow.
		var err error
		if o.baseURL, err = pick("Server URL (type to change)", choices, suggested, true); err != nil {
			return err
		}
		o.baseURL = strings.TrimSpace(o.baseURL)
	}
	if o.baseURL != "" {
		return config.CheckBaseURL(o.baseURL)
	}
	if provider.BaseURL == "" && provider.ID != config.Gemini {
		return errors.New("a server URL is required")
	}
	return nil
}

func chooseKey(ctx context.Context, provider config.Provider) (string, error) {
	if provider.ID == "ollama" {
		return "", nil
	}
	if name := config.KeyFromEnv(provider.ID); name != "" {
		printSystem("Note: " + name + " is set and overrides the saved key. Unset it to use this one.")
	}
	key, err := readSecret(ctx, provider)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(key, " \t") || (key == "" && !provider.KeyOptional) {
		return "", errors.New("no valid API key entered; nothing was changed")
	}
	return key, nil
}

func saveConnection(ctx context.Context, cfg *config.Config, provider config.Provider, o authOptions, key string, saved config.ProviderConfig, interactive bool) error {
	candidate := *cfg
	candidate.Provider, candidate.APIKeyOverride, candidate.ModelOverride = provider.ID, "", o.model
	candidate.LLM.MaxRetries = 0
	candidate.LLM.Timeout = checkTimeout
	settings := config.ProviderConfig{APIKey: key, Model: saved.Model, BaseURL: o.baseURL}
	if provider.ID == config.Gemini {
		candidate.Gemini.APIKey, candidate.Gemini.BaseURL = key, o.baseURL
	} else {
		candidate.Providers = map[string]config.ProviderConfig{provider.ID: settings}
	}

	model, err := checkAndPickModel(ctx, &candidate, o.model, interactive)
	if err != nil {
		return err
	}
	values := [][2]string{
		{config.ProviderKey(provider.ID, "api_key"), key},
		{config.ProviderKey(provider.ID, "model"), model},
		{"provider", provider.ID},
	}
	if o.baseURL != saved.BaseURL {
		values = append(values, [2]string{config.ProviderKey(provider.ID, "base_url"), o.baseURL})
	}
	if err := saveValues(cfg, values); err != nil {
		return err
	}
	printSuccess(fmt.Sprintf("connected to %s with %s", provider.Name, model))
	printSystem("Saved for every project in " + cfg.ConfigFile + ". You will not be asked again.")
	return nil
}
