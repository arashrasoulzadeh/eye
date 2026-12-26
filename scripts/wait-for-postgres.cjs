// Only accept the exact main push. Candidate images become deployable after
// both validation workflows have completed successfully.
async function waitForWorkflow({ github, context, sha, workflow, sleep = ms => new Promise(resolve => setTimeout(resolve, ms)), attempts = 80 }) {
  for (let attempt = 0; attempt < attempts; attempt++) {
    const { data } = await github.rest.actions.listWorkflowRuns({
      ...context.repo, workflow_id: workflow,
      head_sha: sha, branch: "main", event: "push", per_page: 20,
    });
    const run = data.workflow_runs.find(item => item.head_sha === sha && item.head_branch === "main" && item.event === "push");
    if (run?.status === "completed") {
      if (run.conclusion !== "success") throw new Error(workflow + " validation ended with " + run.conclusion);
      return;
    }
    await sleep(30000);
  }
  throw new Error("Timed out waiting for " + workflow + " validation of " + sha);
}

const waitForPostgres = options => waitForWorkflow({ ...options, workflow: "postgres-integration.yml" });
const waitForMainValidation = options => Promise.all([
  waitForWorkflow({ ...options, workflow: "ci.yml" }),
  waitForPostgres(options),
]);

module.exports = { waitForPostgres, waitForMainValidation };
