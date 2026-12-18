const codex = "openai-codex/gpt-6.2-sol";
const deepseek = "deepseek/deepseek-flash";
const modelsByAgent = new Map([
  ["contract", deepseek],
  ["qa", deepseek],
  ["dev", deepseek],
  ["reviewer", codex],
]);

function selector(model) {
  return model && `${model.provider}/${model.id}`;
}

export default function pipelineModels(pi) {
  pi.on("input", (event, ctx) => {
    if (ctx.agent.kind !== "main" || event.text.trimStart().startsWith("/")) return;
    if (selector(ctx.model) === codex) return;

    ctx.ui.notify(`The Analyst requires ${codex}. Run omp login openai-codex and select the model.`, "error");
    return { handled: true };
  });

  pi.on("before_subagent_spawn", (event, ctx) => {
    const requiredModel = modelsByAgent.get(event.agent);
    if (!requiredModel) return;

    if (!ctx.models.list().some(model => selector(model) === requiredModel)) {
      return { block: true, reason: `${event.agent} requires ${requiredModel}, which is unavailable.` };
    }

    return { model: requiredModel };
  });
}
