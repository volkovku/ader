const codex = "openai-codex/gpt-6.2-sol";
const deepseek = "deepseek/deepseek-flash";

// GPT-required roles fall back to DeepSeek when codex is absent. The order
// mirrors retry.fallbackChains in .omp/config.yml.
const gptFallbacks = ["deepseek/deepseek-v4-pro", "deepseek/deepseek-flash"];

const modelsByAgent = new Map([
  ["contract", codex],
  ["qa", deepseek],
  ["dev", deepseek],
  ["reviewer", codex],
]);

function selector(model) {
  return model && `${model.provider}/${model.id}`;
}

function availableSelectors(ctx) {
  return new Set(ctx.models.list().map(model => selector(model)).filter(Boolean));
}

function firstAvailable(ctx, candidates) {
  const have = availableSelectors(ctx);
  return candidates.find(candidate => have.has(candidate));
}

export default function pipelineModels(pi) {
  pi.on("input", (event, ctx) => {
    if (ctx.agent.kind !== "main" || event.text.trimStart().startsWith("/")) return;
    if (selector(ctx.model) === codex) return;

    // GPT is present but not selected → enforce the Analyst on codex.
    if (availableSelectors(ctx).has(codex)) {
      ctx.ui.notify(`The Analyst requires ${codex}. Run omp login openai-codex and select the model.`, "error");
      return { handled: true };
    }

    // GPT absent → let the Analyst run on the DeepSeek fallback.
    ctx.ui.notify(`${codex} is unavailable; the Analyst falls back to DeepSeek.`, "warning");
  });

  pi.on("before_subagent_spawn", (event, ctx) => {
    const requiredModel = modelsByAgent.get(event.agent);
    if (!requiredModel) return;

    if (availableSelectors(ctx).has(requiredModel)) {
      return { model: requiredModel };
    }

    // GPT-required agents fall back to DeepSeek instead of being blocked.
    if (requiredModel === codex) {
      const fallback = firstAvailable(ctx, gptFallbacks);
      if (fallback) {
        ctx.ui.notify(`${event.agent}: ${codex} unavailable; falling back to ${fallback}.`, "warning");
        return { model: fallback };
      }
    }

    return { block: true, reason: `${event.agent} requires ${requiredModel}, which is unavailable.` };
  });
}
