const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const read = path => fs.readFileSync(path, "utf8");

test("release checks retain correctness and baseline recovery", () => {
  const pg = read(".github/workflows/postgres-integration.yml");
  for (const name of ["TestPostgresProductionMigrations", "TestPostgresRLS", "TestPostgresIngestDatabaseRestart",
    "TestPostgresServerReplicaFailover", "TestPostgresIngestSustainedLoad", "TestPostgresReceiptCleanupCapacity"])
    assert.ok(pg.includes(name), name);
  assert.ok(!pg.includes("for profile in"));
  assert.ok(!pg.includes("for workers in"));
});
test("expensive measurements remain available on a separate schedule", () => {
  const perf = read(".github/workflows/performance-profiles.yml");
  assert.match(perf, /schedule:/);
  assert.match(perf, /workflow_dispatch:/);
  for (const name of ["for profile in", "for workers in", "BenchmarkDimensionSummary", "coverpkg"])
    assert.ok(perf.includes(name), name);
  assert.ok(!read(".github/workflows/ci.yml").includes("BenchmarkDimensionSummary"));
});

test("CI runs independent checks in parallel and scopes expensive training safely", () => {
  const ci = read(".github/workflows/ci.yml");
  assert.match(ci, /\n  admin-build:/);
  assert.match(ci, /\n  go-race:/);
  const { needsIntelligence } = require("../../scripts/ci-scope.cjs");
  assert.equal(needsIntelligence(["admin/src/page.tsx", "docs/index.md"]), false);
  assert.equal(needsIntelligence(["admin/src/page.tsx", "internal/service/gru.go"]), true);
  assert.equal(needsIntelligence([".github/workflows/ci.yml"]), true);
  assert.equal(needsIntelligence([]), true);
  assert.equal(needsIntelligence(["unknown-file"]), true);
});

test("PostgreSQL recovery runs on its own disposable database", () => {
  const pg = read(".github/workflows/postgres-integration.yml");
  assert.match(pg, /\n  postgres-recovery:/);
  const [core, recovery] = pg.split("\n  postgres-recovery:");
  assert.ok(!core.includes("TestPostgresServerReplicaFailover"));
  for (const name of ["TestPostgresIngestWorkerConnectionLoss", "TestPostgresIngestDatabaseRestart",
    "TestPostgresServerReplicaFailover", "monthly-usage.sql", "ingest-role.sql", "go run ./server/cmd/server",
    "DB_MIGRATION_MODE: only", "TestPostgresRLSRejectsCrossTenantRead"])
    assert.ok(recovery.includes(name), name);
  assert.match(recovery, /services:\s+postgres:/);
});

test("Kubernetes fixtures opt into integration while Helm defaults to production", () => {
  assert.match(read("deploy/helm/eye/values.yaml"), /environment: production/);
  assert.match(read("deploy/helm/eye/templates/server.yaml"), /\.Values\.server\.environment/);
  assert.match(read("tests/deploy/kubernetes_rollout.py"), /server\.environment=integration/);
});

test("model scope fails closed for unverified main and incomplete comparisons", async () => {
  const { shouldRunIntelligence } = require("../../scripts/ci-scope.cjs");
  const context = { eventName: "push", ref: "refs/heads/main", sha: "new", payload: { before: "old" }, repo: { owner: "o", repo: "r" } };
  let conclusion = "failure";
  let files = [{ filename: "admin/src/page.tsx" }];
  const github = { rest: {
    actions: { listWorkflowRuns: async () => ({ data: { workflow_runs: [{ head_sha: "old", status: "completed", conclusion }] } }) },
    repos: { compareCommits: async () => ({ data: { files } }) },
  } };
  assert.equal(await shouldRunIntelligence({ github, context }), true);
  conclusion = "success";
  assert.equal(await shouldRunIntelligence({ github, context }), false);
  files = [{ filename: "docs/a.md", previous_filename: "train/a.py" }];
  assert.equal(await shouldRunIntelligence({ github, context }), true);
  files = Array.from({ length: 300 }, () => ({ filename: "docs/a.md" }));
  assert.equal(await shouldRunIntelligence({ github, context }), true);
  github.rest.repos.compareCommits = async () => { throw Error("offline"); };
  assert.equal(await shouldRunIntelligence({ github, context }), true);
});
