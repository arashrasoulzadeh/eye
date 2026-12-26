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
