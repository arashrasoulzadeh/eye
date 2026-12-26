// Only skip training for changes proven unrelated to model code. Unknown
// paths, truncated comparisons and API failures must run the full check.
function needsIntelligence(paths) {
  return !paths.length || paths.some(path =>
    !/^(admin\/|docs\/|web-sdk\/|sdk-(?:go|node|python|android|swift|flutter|react-native)\/)/.test(path)
  );
}

async function shouldRunIntelligence({ github, context }) {
  const { eventName, payload, repo } = context;
  let base, head;
  if (eventName === "pull_request") {
    base = payload.pull_request?.base?.sha;
    head = payload.pull_request?.head?.sha;
  } else if (eventName === "push" && context.ref === "refs/heads/main") {
    base = payload.before;
    head = context.sha;
    if (!base || /^0+$/.test(base)) return true;
    try {
      // A failed or still-running previous main must never be treated as
      // validated merely because the latest change touches documentation.
      const { data } = await github.rest.actions.listWorkflowRuns({
        ...repo, workflow_id: "ci.yml", head_sha: base, branch: "main", event: "push", per_page: 20,
      });
      if (!data.workflow_runs.some(run => run.head_sha === base && run.status === "completed" && run.conclusion === "success"))
        return true;
    } catch { return true; }
  } else return true;
  if (!base || !head) return true;
  try {
    const { data } = await github.rest.repos.compareCommits({ ...repo, base, head, per_page: 100 });
    if (!Array.isArray(data.files) || data.files.length >= 300) return true;
    const paths = data.files.flatMap(file => [file.filename, ...(file.previous_filename ? [file.previous_filename] : [])]);
    return needsIntelligence(paths);
  } catch { return true; }
}

module.exports = { needsIntelligence, shouldRunIntelligence };
