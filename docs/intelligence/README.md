# Intelligence and model lifecycle

The Intelligence workspace exports training batches, displays the installed and latest global model, downloads releases and shows the last successful inference and inference log. The legacy labels, models and training routes redirect to this workspace; they are not independent editors.

## Training workflow

1. Select the tenant scope and time range and download the training CSV.
2. Review normalized sequences and coarse timing for privacy. Share production batches privately.
3. Put reviewed batches in train/data/ in the training repository. The default is this repository. Set TRAINING_DATA_REPOSITORY for another repository and TRAINING_DATA_TOKEN for private access.
4. Run **Train global intelligence model** in GitHub Actions. Epochs range from 1 to 100 (default 30).
5. The trainer holds out one batch when multiple batches exist; with one CSV it holds out session sequences, keeping identical sequences together. A single file requires at least two distinct sequences with transitions.

The three-layer GRU learns next-event predictions from up to 128 normalized events and coarse time gaps. Schema 2 publishes actual trained weights for local Go CPU inference; schema 1 cached models remain supported. Purchase and retention estimates retain their existing frequency-based methods. A new release must meet the held-out quality gates. The workflow publishes a versioned eye-global-model.json release asset. Eye verifies the digest and caches the bundle locally. Inference runs locally and remains available during download outages if a valid model is cached.

## Offline registry

Validated buyer artifacts use models/global/buyer/manifest.json and model.json. Tenant overrides use models/tenants/<tenant-id>/buyer/. The server verifies manifest checksums. Tenant artifacts override global artifacts.

Publish with deploy/publish-model.sh and update the model volume with deploy/update-models.sh. The update validates artifacts and backs up the existing volume before activation.

## Monitoring

Check installed version, latest release, last successful model and inference log. A model score is an estimate, not a verified user outcome. Monitor quality on held-out data and avoid overlapping training exports.

Sources: [training](https://github.com/arashrasoulzadeh/eye/blob/main/train/README.md), [registry](https://github.com/arashrasoulzadeh/eye/blob/main/models/README.md).


## Synthetic journey generation

The Intelligence page includes a generation panel using the installed schema-2 global GRU. Enter 1–16 comma-separated normalized event names from the model vocabulary (for example `navigation, engagement` if both are present), select 1–8 generated steps, a time-gap bucket and a random seed, then select Generate journey. The response displays the installed model version, seed, sampled events and their conditional probabilities. Change the seed to explore alternatives; the same model, prefix, bucket and seed produce the same continuation.

This is a fixed-length autoregressive simulation at temperature 1, not a forecast of an individual user, a causal estimate, or a calibrated session-completion probability. The gap bucket is an explicit assumption for every transition in the input and continuation (0: under one second; 1: one to under ten seconds; 2: ten to under sixty seconds; 3: sixty seconds or more). The model does not learn a stopping token or generate time gaps. Do not enter user identifiers, payloads, or other private data.

`POST /intelligence/users?action=generate` uses existing workspace administrator authorization. It is global rather than tenant-scoped: it reads only the installed bundle and does not read or write tenant events, users, sessions or predictions. Send one JSON object within 4 KiB, e.g. `{"events":["navigation"],"steps":4,"gap_bucket":1,"seed":42}`. The seed is an integer from 0 to 2147483647. Unknown vocabulary events and invalid input return 400, an oversized request returns 413, a missing or invalid GRU returns 503, and concurrent generation in the same process returns 429. Responses are not cacheable. Schema-1 installations do not support generation; install a validated GRU release first.
