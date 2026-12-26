// A publish triggered by CI must also wait for the PostgreSQL run for the
// exact same main commit. Never accept a pull-request or different-SHA run.
async function waitForPostgres({ github, context, sha, sleep = ms => new Promise(resolve => setTimeout(resolve, ms)), attempts = 80 }) {
  for (let attempt = 0; attempt < attempts; attempt++) {
    const { data } = await github.rest.actions.listWorkflowRuns({
      ...context.repo, workflow_id: "postgres-integration.yml",
      head_sha: sha, branch: "main", event: "push", per_page: 20,
    });
    const run = data.workflow_runs.find(item => item.head_sha === sha && item.head_branch === "main" && item.event === "push");
    if (run?.status === "completed") {
      if (run.conclusion !== "success") throw new Error(`PostgreSQL validation ended with ${run.conclusion}`);
      return;
    }
    await sleep(30000);
  }
  throw new Error("Timed out waiting for PostgreSQL validation of " + sha);
}

module.exports = { waitForPostgres };
