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
