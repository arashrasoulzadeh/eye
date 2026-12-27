import { describe, expect, it } from "vitest";
import { readAnomalyEvidence } from "./anomaly-evidence";

const good = {
  latest: { bucket: 900, count: 90 },
  baseline: [{ bucket: 300, count: 10 }, { bucket: 600, count: 12 }],
  threshold: 3,
  direction: "increase",
};

describe("readAnomalyEvidence", () => {
  it("accepts aligned increases and flat-baseline decreases", () => {
    expect(readAnomalyEvidence(good, 90)).toEqual(good);
    const down = {...good, latest:{bucket:900,count:0}, direction:"decrease",
      baseline:[{bucket:300,count:10},{bucket:600,count:10}]};
    expect(readAnomalyEvidence(down, 0)).toEqual(down);
  });
  it("rejects malformed, unordered and scope-inconsistent evidence", () => {
    for (const value of [
      undefined, null, [], {...good,direction:"decrease"},
      {...good,latest:{bucket:900,count:91}},
      {...good,baseline:[...good.baseline].reverse()},
      {...good,baseline:[{bucket:300,count:10},{bucket:300,count:12}]},
      {...good,baseline:[{bucket:300,count:10},{bucket:900,count:12}]},
      {...good,threshold:Infinity}, {...good,threshold:-1},
      {...good,baseline:[{bucket:300,count:10}]},
      {...good,latest:{bucket:8640000000001,count:90}},
      {...good,baseline:[{bucket:300,count:10},{bucket:600,count:-1}]},
    ]) expect(readAnomalyEvidence(value,90)).toBeNull();
  });
});

it("accepts only bounded valid peer evidence from newer servers", () => {
  const peer = { event_name: "checkout", z_score: 4, direction: "increase" };
  expect(readAnomalyEvidence({ ...good, peers: [peer] }, 90)?.peers).toEqual([peer]);
  expect(readAnomalyEvidence({ ...good, peers: [peer, peer, peer, peer] }, 90)?.peers).toBeUndefined();
  expect(readAnomalyEvidence({ ...good, peers: [{ ...peer, z_score: Infinity }] }, 90)?.peers).toBeUndefined();
});
