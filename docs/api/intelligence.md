# Intelligence API contracts

Use `/intelligence/users` with admin authentication and the action query parameter. Except for the first four actions, tenant_id is required. Methods below are intended usage; some handler branches do not enforce the method.

## Behavior model evaluation and promotion

Behavior drift compares per-profile segment prevalence in the model's training baseline with the current matching population: all profiles for the global model, only the selected tenant for a tenant model. Repeated tags count once per profile. Include both new and disappeared segments; sum the absolute differences in prevalence and cap at one. Overlapping segments are allowed, so this is not a probability or a significance test. Existing warning (0.15) and drifted (0.3) thresholds are unchanged.

If either population is empty, the baseline is missing/invalid, or current tags are malformed, the evaluation records `Status: insufficient_data`. The JSON-encoded `Details` contains `drift_method: segment_prevalence_l1_capped`, `drift_available` and `current_profiles`. When unavailable, the stored numeric drift score is a placeholder, not a measured zero; the Prometheus drift series is removed and health is zero. Before promoting a behavior model, run a new evaluation under this method. Older evaluation records without its evidence marker and unavailable or drifted evaluations cannot authorize promotion. Existing promoted models are not automatically rolled back. This corrects behavior monitoring; it is not a new held-out predictor or a transactional snapshot of a concurrently changing population.

## Supervised evaluation metrics

The supervised evaluation runs the selected latest Gaussian Naive Bayes candidate directly on current matched feature snapshots, rather than reusing cached scores from previously applied models. Each non-denied tenant-scoped label row retains the existing one-vs-rest interpretation. Missing snapshots or empty, malformed or nonnumeric feature maps are excluded. Database failures, unsupported or invalid candidate parameters, nonfinite predictions and zero usable examples fail evaluation rather than writing misleading metrics.

Accuracy, precision, recall and F1 use a 0.5 classification threshold. Brier score averages squared probability error over the successfully scored rows; ten-bin expected calibration error compares each bin's mean probability with its observed positive-label frequency, weighted by the bin's evaluated population. The JSON-encoded `Details` includes `supervised_method: current_candidate_labeled_rows`, `supervised_samples` and `eligible_label_rows`. These counts refer to label rows, not distinct people. Current labels and snapshots may overlap training data, so these are descriptive evaluation metrics, not independent held-out performance or a guarantee of calibration on future traffic. Historical evaluations are not recomputed and existing supervised promotion policy is unchanged.

## Model lifecycle consistency

Promotion checks the latest evaluation and updates the previous/candidate statuses and the existing scoring operation in a single database transaction. An already promoted latest model is returned without applying its scores again. Rollback accepts only a previously rolled-back, lower-version parent within the same tenant and model label; a missing, self-referential, cross-scope or otherwise invalid parent is rejected. Supervised rollback re-scores current tenant profiles using the restored model's parameters in the same transaction. Failure of a status update or score application rolls back the transaction. Existing PostgreSQL model rows in the selected scope are locked in a consistent order, and ambiguous multiple-promoted states are rejected.

This is not a full historical snapshot restore: existing heuristic/model tags do not have provenance to remove stale tags safely, and cumulative behavior-layer effects are not reversed by metadata rollback. Global behavior layers retain their existing application scope; concurrent model inserts, refresh jobs and external registry artifact application are not serialized by these locks. Separate global GRU release and registry policies are unchanged.

| Action | HTTP | Contract |
|---|---|---|
| `model-status` | GET | Installed and latest release |
| `download-model` | POST | Install release |
| `training-csv` | GET | CSV; optional tenant_id, from_ts, to_ts |
| `inference-log` | GET | Latest 50 runs; optional tenant and time |
| `label` | POST | JSON fingerprint, label, source; 204 |
| `suggestions` | GET | Up to 50 suggestions |
| `review` | POST | JSON fingerprint, label, decision |
| `pipeline` | POST | Optional retry_id; pipeline run |
| `pipeline-status` | GET | Latest 20 runs |
| `readiness` | GET | label defaults to buyer |
| `training` | GET | label; latest 20 runs |
| `models` | GET | label; up to 100 models |
| `model-layers` | GET | label; up to 100 layers |
| `evaluations` | GET | label; up to 100 evaluations |
| `train` | POST | label defaults to auto; 422 on failure |
| `model` | GET | task defaults to buyer; scope and manifest |
| `evaluation` | GET / POST | Read or evaluate latest; label defaults to behavior |
| `quality` | GET / POST | Read or assess data quality |
| `alerts` | GET | status; up to 100 alerts |
| `resolve-alert` | POST | id required; 204 |
| `promote` | POST | label defaults to behavior |
| `rollback` | POST | label defaults to behavior |
| `export` | POST | label defaults to buyer; scope defaults to global |
| `refresh` | POST | Returns refreshed count |

Without action, the handler lists users with limit. Run model-changing actions only with appropriate authorization.

## Statistical anomaly evidence

Admin-authenticated `GET /anomalies` and its existing `page=true` response retain the prior anomaly fields and add an optional `evidence` object for each flagged tenant/event pair. It contains `latest: {bucket, count}`, `baseline: [{bucket, count}, ...]` (oldest first), `threshold` and `direction` (`increase` or `decrease`). Bucket values are aggregate snapshot Unix seconds. The baseline is the exact rolling window used for the finding (five prior samples by default); per-pair reads are limited to that window plus the latest sample. The existing z-score detector is unchanged: positive deviations above threshold, or any change against a flat baseline. The evidence is not a causal explanation, confidence probability, real-time event series or global time-range query.
