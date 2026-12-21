import assert from "node:assert/strict";
import pipelineModels from "../extensions/pipeline-models.js";

const sol = { provider: "openai-codex", id: "gpt-6.2-sol" };
const luna = { provider: "openai-codex", id: "gpt-6-luna" };
const other = { provider: "deepseek", id: "deepseek-flash" };
const handlers = new Map();
const notices = [];
let effort = "xhigh";
pipelineModels({
  on: (event, handler) => handlers.set(event, handler),
  getThinkingLevel: () => effort,
  setThinkingLevel: level => { effort = level; },
});

const ctx = {
  agent: { kind: "main" },
  model: sol,
  models: { list: () => [sol, luna, other] },
  ui: { notify: text => notices.push(text) },
};
const input = handlers.get("input");
assert.equal(input({ text: "Continue with RED" }, ctx), undefined);
assert.equal(effort, "medium", "resumed Sol sessions use medium in the main workflow");
assert.equal(input({ text: "Start GREEN" }, { ...ctx, model: other })?.handled, true);
assert.match(notices.at(-1), /requires openai-codex\/gpt-6\.2-sol/);
assert.equal(input({ text: "/model" }, { ...ctx, model: other }), undefined);

const spawn = handlers.get("before_subagent_spawn");
const routes = {
  dev: "openai-codex/gpt-6.2-sol:medium",
  qa: "openai-codex/gpt-6-luna:medium",
  reviewer: "openai-codex/gpt-6.2-sol:high",
};
for (const [agent, model] of Object.entries(routes)) {
  const request = { agent, patterns: ["deepseek/deepseek-flash"] };
  assert.deepEqual(spawn(request, ctx), { model });
  assert.equal(spawn(request, { ...ctx, models: { list: () => [other] } })?.block, true);
}
assert.equal(spawn({ agent: "qa" }, { ...ctx, models: { list: () => [sol] } })?.block, true,
  "QA does not silently switch to the available Sol model");

console.log("Pipeline model routing checks passed.");
