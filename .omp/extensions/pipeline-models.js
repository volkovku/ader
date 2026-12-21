const sol = "openai-codex/gpt-6.2-sol";
const luna = "openai-codex/gpt-6-luna";

const modelsByAgent = new Map([
  ["qa", [luna, "medium"]],
  ["dev", [sol, "medium"]],
  ["reviewer", [sol, "high"]],
]);

function selector(model) {
  return model && `${model.provider}/${model.id}`;
}

export default function pipelineModels(pi) {
  pi.on("input", (event, ctx) => {
    if (ctx.agent.kind !== "main" || event.text.trimStart().startsWith("/")) return;
    if (selector(ctx.model) === sol) {
      if (pi.getThinkingLevel() !== "medium") pi.setThinkingLevel("medium");
      return;
    }

    ctx.ui.notify(`The main Ader workflow requires ${sol}. Use /model to select it with medium effort.`, "error");
    return { handled: true };
  });

  pi.on("before_subagent_spawn", (event, ctx) => {
    const route = modelsByAgent.get(event.agent);
    if (!route) return;

    const [model, effort] = route;
    if (ctx.models.list().some(candidate => selector(candidate) === model)) {
      return { model: `${model}:${effort}` };
    }
    return { block: true, reason: `${event.agent} requires ${model}, which is unavailable. No model fallback.` };
  });
}
