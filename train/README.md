# Global intelligence training

Download the training CSV from Intelligence in Eye. The sidebar tenant selects the export scope. Share production batches privately. The export contains normalized sequences and coarse timing, which can still be identifying when combined with other data.

By default, the workflow reads every CSV under `train/data/` from [arashrasoulzadeh/eye](https://github.com/arashrasoulzadeh/eye). Submit synthetic or privacy-reviewed public batches there. The default source needs no training-data token.

To use another repository, set the Actions variable `TRAINING_DATA_REPOSITORY` to its GitHub URL or `owner/repo`. Place the reviewed CSVs in that repository's `train/data/` folder. Public repositories can be cloned without credentials. For a private repository, set the Actions secret `TRAINING_DATA_TOKEN` to a token with read access.

Run **Train global intelligence model** in GitHub Actions. Keep distinct contributors in separate batches and avoid overlapping exports. With multiple batches, the trainer holds out one batch. With one CSV, it holds out session sequences and keeps identical sequences together. A single file needs at least two distinct sequences with transitions. Set **epochs** in the workflow to control GRU training (default 30, range 1–100). The three-layer GRU uses 64-dimensional embeddings and hidden states, up to 128 events, and coarse time gaps. It exports actual weights in schema 2 for native Go inference. Training and evaluation use deterministic bounded samples of up to 50,000 transitions each. A model must match or exceed the transition baseline and the previous release on held-out next-event accuracy without worsening outcome Brier scores; subsequent GRU releases must improve. Purchase and retention estimates remain frequency-based.

The workflow publishes a versioned `eye-global-model.json` release asset. Eye polls GitHub Releases, verifies the asset digest, and caches the bundle locally. Successful inference is recorded per tenant in Intelligence. Models and their outputs stay available locally during download outages.


### Held-out GRU quality report

Every GRU candidate reports sampled held-out transition count, known-target count/fraction, exact top-1 and top-3 accuracy, mean predicted confidence, ten-bin expected calibration error (ECE) and conditional negative log likelihood (NLL) for known targets. Unknown targets count as misses for top-k and calibration; their probability is not fabricated for NLL. NLL is null when no held-out targets are in the vocabulary. The same deterministic bounded sample is used as the existing release gate. All metrics are printed before the release decision; released artifacts include them under evaluation. The existing top-1 and outcome Brier non-regression gates are unchanged. These are aggregate offline holdout measurements, not live calibration guarantees or evidence of cross-tenant generalization.
