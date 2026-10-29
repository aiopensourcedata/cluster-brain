export const aiProviders: Record<
  string,
  {
    label: string;
    keyLabel: string;
    endpoint: string;
    model: string;
    keysURL: string;
  }
> = {
  ollama: {
    label: "Ollama (local)",
    keyLabel: "Ollama",
    endpoint: "http://127.0.0.1:11434",
    model: "",
    keysURL: "",
  },
  openrouter: {
    label: "OpenRouter",
    keyLabel: "OpenRouter",
    endpoint: "https://openrouter.ai",
    model: "openrouter/free",
    keysURL: "https://openrouter.ai/settings/keys",
  },
  openai: {
    label: "OpenAI (GPT)",
    keyLabel: "OpenAI",
    endpoint: "https://api.openai.com",
    model: "gpt-5.4-mini",
    keysURL: "https://platform.openai.com/api-keys",
  },
  glm: {
    label: "Z.ai (GLM)",
    keyLabel: "Z.ai",
    endpoint: "https://api.z.ai",
    model: "glm-5.3",
    keysURL: "https://z.ai/manage-apikey/apikey-list",
  },
  anthropic: {
    label: "Anthropic (Claude)",
    keyLabel: "Anthropic",
    endpoint: "https://api.anthropic.com",
    model: "claude-haiku-5-5",
    keysURL: "https://platform.claude.com/settings/keys",
  },
  gemini: {
    label: "Google Gemini",
    keyLabel: "Google Gemini",
    endpoint: "https://generativelanguage.googleapis.com",
    model: "gemini-3.8-flash",
    keysURL: "https://aistudio.google.com/apikey",
  },
  deepseek: {
    label: "DeepSeek",
    keyLabel: "DeepSeek",
    endpoint: "https://api.deepseek.com",
    model: "deepseek-flash",
    keysURL: "https://platform.deepseek.com/api_keys",
  },
};

export function providerEndpoints(provider: string, allowed: string[]) {
  const cloudOrigins = Object.entries(aiProviders)
    .filter(([name]) => name !== "ollama")
    .map(([, info]) => info.endpoint);
  return allowed.filter((origin) =>
    provider === "ollama"
      ? !cloudOrigins.includes(origin)
      : origin === aiProviders[provider]?.endpoint,
  );
}
