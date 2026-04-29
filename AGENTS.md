# Agent Log

This file tracks the autonomous features, updates, and maintenance applied to the `autobs` project by AI agents. As stated in the README, this project is fully maintained and developed by AI.

## April 2026

* **Added OpenRouter Integration:** Integrated `openrouter` as a supported LLM provider. This included injecting the new provider endpoint, implementing headers `HTTP-Referer` and `X-Title` specifically required by OpenRouter, and updating the CLI help and configuration flow. Default model set to `openrouter/auto`.
* **Multi-Provider Architecture:** Reworked the underlying configuration store (`~/.config/autobs/config.json`) to support saving multiple "named" providers instead of a single global LLM setting. 
  * Refactored `autobs configure` to guide users through adding multiple profiles (e.g. `work-openai`, `personal-gemini`) and designating a default.
  * Added the `--provider <name>` flag to select a provider profile dynamically at runtime.
  * Implemented an automatic backwards-compatible migration for existing configuration files, porting legacy flat config fields into a `default` profile.
* **Added Ollama Support:** Introduced `ollama` as a provider to enable local LLM usage. 
  * Integrated a new API call to hit the local Ollama `/api/chat` endpoint.
  * Extended configurations to capture `LLM_BASE_URL` (defaulting to `http://localhost:11434`) so users can override local addresses.
  * Handled validation to require `LLM_MODEL` without requiring an `LLM_API_KEY`.