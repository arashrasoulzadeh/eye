const test = require("node:test");
const assert = require("node:assert/strict");
const { waitForPostgres } = require("../../scripts/wait-for-postgres.cjs");

function fixture(runs) {
  let calls = 0;
  return {
    sha: "abc", attempts: runs.length, sleep: async () => {},
    context: { repo: { owner: "owner", repo: "eye" } },
    github: { rest: { actions: { listWorkflowRuns: async (args) => {
      assert.equal(args.head_sha, "abc");
      assert.equal(args.event, "push");
      return { data: { workflow_runs: runs[calls++] } };
    } } } },
  };
}

test("waits for the exact main push", async () => {
  await waitForPostgres(fixture([
    [{ head_sha: "other", head_branch: "main", event: "push", status: "completed", conclusion: "success" }],
    [{ head_sha: "abc", head_branch: "main", event: "push", status: "in_progress" }],
    [{ head_sha: "abc", head_branch: "main", event: "push", status: "completed", conclusion: "success" }],
  ]));
});

test("rejects failed or missing validation", async () => {
  await assert.rejects(waitForPostgres(fixture([[{ head_sha: "abc", head_branch: "main", event: "push", status: "completed", conclusion: "failure" }]])), /failure/);
  await assert.rejects(waitForPostgres(fixture([[]])), /Timed out/);
});

test("CI and PostgreSQL are both required before promoting candidates", async () => {
  const { waitForMainValidation } = require("../../scripts/wait-for-postgres.cjs");
  const calls = [];
  const options = fixture([[{ head_sha: "abc", head_branch: "main", event: "push", status: "completed", conclusion: "success" }]]);
  options.github.rest.actions.listWorkflowRuns = async args => {
    calls.push(args.workflow_id);
    return { data: { workflow_runs: [{ head_sha: "abc", head_branch: "main", event: "push", status: "completed", conclusion: "success" }] } };
  };
  options.attempts = 2;
  await waitForMainValidation(options);
  assert.deepEqual(calls.sort(), ["ci.yml", "postgres-integration.yml"]);
});

test("failed CI prevents promotion even when PostgreSQL succeeds", async () => {
  const options = fixture([[]]);
  options.github.rest.actions.listWorkflowRuns = async ({ workflow_id }) => ({
    data: { workflow_runs: [{ head_sha: "abc", head_branch: "main", event: "push",
      status: "completed", conclusion: workflow_id === "ci.yml" ? "failure" : "success" }] },
  });
  const { waitForMainValidation } = require("../../scripts/wait-for-postgres.cjs");
  await assert.rejects(waitForMainValidation(options), /ci.yml.*failure/);
});

test("only verified candidates receive deployment tags", () => {
  const workflow = require("node:fs").readFileSync(".github/workflows/publish-images.yml", "utf8");
  const promotion = workflow.split("  promote:")[1].split("  release:")[0];
  assert.match(promotion, /always\(\)/);
  assert.match(promotion, /waitForMainValidation/);
  assert.ok(promotion.indexOf("waitForMainValidation") < promotion.indexOf("Promote verified candidates"));
  assert.match(promotion, /needs\.publish\.result == 'success'/);
  assert.match(promotion, /candidate-\$TARGET_SHA/);
  assert.match(promotion, /sha-\$TARGET_SHA/);
  assert.match(workflow, /'candidate-'/);
});
