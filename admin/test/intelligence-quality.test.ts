import { expect, it } from "vitest";
import { normalizeQuality } from "@/lib/intelligence-quality";

it("normalizes the server's Go model fields for the quality panel", () => {
  expect(normalizeQuality({ Status: "healthy", CoverageScore: 0.8, Profiles: 12, Events: 20,
    Sessions: 4, MissingIdentity: 2, MissingFeatures: 1, DuplicateUsers: 3 })).toEqual({
    status: "healthy", coverage_score: 0.8, profiles: 12, events: 20, sessions: 4,
    missing_identity: 2, missing_features: 1, duplicate_users: 3,
  });
});
