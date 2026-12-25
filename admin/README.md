# Eye admin

Next.js admin console for the Eye analytics service. The app talks to the Go backend via its authenticated server-side proxy.

## Development

From this directory, install dependencies and start the app:

```sh
npm ci
npm run dev
```

Set `ADMIN_API_KEY` to match the server and configure `BACKEND_URL` (defaults to `http://localhost:8080`). Start the backend from the repository root with `make server`, then open http://localhost:3000 and sign in.

## Validation

```sh
npm test
npm run lint
npm run build
```

The Playwright suite (`npm run test:e2e`) requires a running backend and admin console. See the [project setup guide](../docs/getting-started/README.md) and [admin guide](../docs/admin/README.md).

The route registry in `src/lib/navigation.ts` defines sidebar groups, page search and active route titles. Add new non-redirect dashboard routes there and provide their Persian labels in the shared language context.
