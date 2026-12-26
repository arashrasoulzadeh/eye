# Eye admin design update

> Pending work and new improvement findings are tracked only in [todo.md](todo.md). This document records the design specification and completed migration history.

## Scope and status

This is the design specification and migration history for the admin application. The shared visual migration covers the App Router pages and retains editable dashboard layouts. Route-specific behavior remains owned by each page.

Checked page entries indicate shared visual migration or redirect coverage. Interaction and responsive verification is tracked separately below. The route list reflects the current App Router pages. API routes are outside the visual scope.

## Design language

- **Hierarchy** — One page title, a short description when useful, one primary action, and a consistent location for scope and filters. Group content by task.
- **Color** — Use semantic tokens for background, surface, text, muted text, border, accent, success, warning and danger. Reserve status colors for meaningful states. Provide text or icons alongside color.
- **Typography** — Use the shared sans font for interface text and monospace for IDs, code and payloads. Use a consistent title, section heading, body, label and caption scale. Use tabular numerals for comparable metrics.
- **Spacing** — Use a four-pixel spacing scale. Give related controls tighter spacing and separate sections with more space. Prefer flat surfaces, restrained borders and a single radius scale.
- **Layout** — Use the shared application shell and content width. Stack controls and cards on narrow screens. Keep wide tables horizontally scrollable and preserve access to row actions.
- **Interaction** — Give every control visible focus, hover, disabled and pending states. Confirm destructive actions with the target and consequence. Preserve entered values on recoverable errors.
- **Language** — Route all interface strings through the shared translation layer. Support Persian RTL, logical spacing, mixed-direction IDs and localized numbers and dates. Preserve the existing synchronous language hydration behavior.
- **Accessibility** — Use landmarks, ordered headings, associated labels, keyboard-operable controls and accessible names. Announce loading and errors appropriately. Restore focus after dialogs.
- **Motion** — Keep transitions brief and functional. Respect reduced-motion preferences. Avoid layout shifts while loading.
- **Themes** — Check light and dark palettes for contrast, focus visibility and chart legibility. Avoid hard-coded colors in page components.

## Component architecture

Build composable primitives with typed props and explicit variants. Separate data fetching, domain logic and presentation. Reuse existing components where possible, and migrate page-specific markup to shared patterns when the behavior is genuinely shared. Avoid a single component with a prop for every page.

### Foundations

- **Design tokens** — Consolidate color, spacing, typography, radius, elevation and motion values in the shared stylesheet. Document light and dark values and remove conflicting page-level literals.
- **App shell** — Standardize sidebar, top bar, content width, scope selectors, navigation search and mobile navigation. Keep navigation routes in the shared registry.
- **Page header** — Provide title, description, breadcrumbs, primary action and secondary actions. Support detail pages and responsive action wrapping.
- **Section** — Provide heading, supporting text, optional action and content spacing. Use semantic headings and avoid unnecessary nested cards.
- **Surface** — Extend Card with restrained variants for panels, interactive cards and inset content. Keep padding explicit.
- **Typography** — Provide reusable heading, body, caption, code and metric styles without wrapping every text node.

### Controls and feedback

- **Button and link** — Standardize primary, secondary, ghost and danger variants, sizes, loading behavior and icon alignment. Keep navigation links semantic.
- **Form field** — Compose label, input, select, textarea, help and error text with stable IDs and accessible descriptions. Cover required, disabled and invalid states.
- **Combobox** — Reuse searchable selection for tenant and event pickers. Support keyboard navigation, empty results and clear behavior.
- **Notice** — Provide inline information, warning, error and success messages with optional recovery actions.
- **Toast** — Use transient feedback for completed actions. Keep errors that require action visible in the page.
- **Badge** — Use consistent semantic tones and text labels for status. Keep decorative categories separate from severity.
- **Tabs and disclosure** — Use tabs for peer views and disclosure for secondary detail. Preserve keyboard and focus behavior.

### Data presentation

- **Dashboard widgets** — Retain the existing shared layout editor. Align its card frame, controls and catalog with the final design tokens.

### Existing component inventory

| Existing components | Target responsibility |
| --- | --- |
| Sidebar, AdminTopbar, CommandPalette | App shell, navigation and discovery |
| TenantContext, TimeRangeContext, LanguageContext | Shared scope, time and language state |
| Button, Input, Combobox, HelpIcon | Controls, fields and contextual help |
| Card, Badge, DashboardWidgetFrame | Surfaces, status and metric presentation |
| DataTable, EntityLink, EventExplorer | Tabular data and resource navigation |
| Chart, DashboardEvents, PinnedFunnelCard | Charts and dashboard data panels |
| ConfirmDialog, Toast, CopyButton, useClipboardFeedback | Confirmation and feedback |
| JsonView, LiveCounter, LiveSession | Payloads and live activity |
| AdvancedCohortPreview, JourneyGeneration, IntelligenceTags | Domain-specific presentation composed from primitives |
| SDKSetupDiagnostics, SavedReportRename, SharedReportGate | Setup, editing and access-state patterns |

## Page migration history

Each entry records the intended composition. Shared page hierarchy and controls have been migrated across these routes. The route coverage test checks shared headings and explicit redirects, including detail clients. The three legacy intelligence routes redirect to the intelligence workspace.

### Overview and entry

- `/` — Keep the redirect to login; verify the destination and absence of an intermediate flash.
- `/login` — Center a compact sign-in form with clear field labels, pending state, error feedback and language switch.
- `/dashboard` — Align the editable widget grid, layout selector, scope, export and edit controls with the shared header and metric patterns. Verify conflicts and empty layouts.

### Analysis

- `/analytics` — Use a query form section, compact scope controls, chart panel and share action.
- `/query` — Separate query inputs from results, expose validation near fields and use the shared result table.
- `/dimensions` — Group event and dimension selectors above a ranked breakdown with explicit missing values.
- `/analytics/funnel` — Use a step editor, conversion summary, chart and pin controls with clear validation.
- `/analytics/retention` — Group cohort inputs and retention results; label time intervals and empty cohorts.
- `/analytics/journeys` — Present generation inputs, journey results and errors in reusable sections.
- `/analytics/calculated-metrics` — Use a metric editor and definition list with clear calculation errors.
- `/analytics/ask` — Separate the question input, interpreted query and result visualization.
- `/graphs` — Use a focused chart panel with consistent controls and data states.
- `/questions` — Use a saved-report table with rename, open and delete actions.

### Activity

- `/stream` — Show live connection state, filters and a readable event list with pause or recovery where supported.
- `/events` — Use the shared filter bar and table with resource links and payload inspection.
- `/events/[id]` — Use the detail view with metadata, payload and linked session.
- `/sessions` — Use the shared table, scope filters and session links.
- `/sessions/[id]` — Use a metadata summary and chronological event timeline.
- `/users` — Use a searchable table with identity and activity summaries.
- `/users/[id]` — Group profile, sessions and recent events with clear missing fields.
- `/intelligence` — Separate investigation filters, evidence and predictions with status labels.
- `/intelligence/labels` — Use a review form with evidence, validation and save feedback.
- `/intelligence/models` — Use a model table and detail sections for status and evaluation.
- `/intelligence/training` — Group training inputs, run status and results with clear pending and failure states.
- `/leaderboards` — Separate board configuration, scoring rules and standings; confirm moderation actions.

### Product

- `/cohorts` — Compose rule editing, preview and membership actions with explicit loading states.
- `/feature-flags` — Use a status table and clearly confirm changes affecting a tenant.
- `/experiments` — Group experiment configuration, status and results with lifecycle actions.
- `/schemas` — Use a versioned list and code viewer with validation feedback.
- `/test-event` — Use a structured form, payload preview and response notice.
- `/cdn-test` — Use setup diagnostics, test controls and readable result states.

### Operations

- `/health` — Use status summaries and grouped dependency panels with timestamps.
- `/operations` — Group operational metrics, current state and recovery actions.
- `/alerts` — Use a rule table and editor with destination validation and test feedback.
- `/anomalies` — Group severity, evidence, investigation links and time scope.
- `/dead-letters` — Use a failure table and payload detail; confirm retry or removal where supported.
- `/replay` — Show tenant and time scope, consequences, confirmation and run feedback.
- `/slo` — Present target, observed value, error budget and time range in consistent panels.
- `/compression` — Group storage metrics, recommendations and assessment status.
- `/aggregations` — Use a rule table and editor with backfill status and validation.

### Administration

- `/tenants` — Use a directory table with create and detail actions.
- `/tenants/[id]` — Group identity, usage, quotas and credential actions; protect sensitive values.
- `/admin-users` — Use a role and status table with accessible invitation and editing forms.
- `/admin-teams` — Group team list, membership editor and role controls.
- `/audit-log` — Use a filterable table with timestamp, actor and expandable details.
- `/settings` — Group settings into labeled sections with validation and save feedback.

## Implementation and verification history

- Establish shared primitive tests before changing behavior. See `admin/test/design-system.test.tsx` and `admin/test/tabs.test.tsx`.
- Migrate the shell, page hierarchy, section surfaces and shared controls. See `DesignSystem.tsx`, `FormField.tsx`, `Sidebar.tsx` and `globals.css`.
- Replace repeated card headers with semantic sections and use shared input styling.
- Verify route hierarchy coverage with `admin/test/design-coverage.test.ts`.
- Check tab arrow navigation and form error associations in component tests.
- Run admin unit tests, TypeScript, lint on changed components and the production build.
- Keep dashboard layout editing and conflict handling in the shared widget workflow.
- Run browser checks for login, tenant creation and deletion, dashboard editing, navigation and search.
- Check navigation route headings and horizontal overflow at mobile, tablet and desktop widths in English and Persian, with light and dark themes. See `admin/e2e/design-coverage.spec.ts`.

The shared components support keyboard navigation, visible focus, reduced motion and semantic status feedback. Browser coverage includes the navigation route matrix, login, tenant editing and dashboard editing. Manual review remains necessary for domain-specific workflows and translations.

## Interface simplification

- Keep analytics configuration in a separate, keyboard-accessible report settings dialog.
- Use a single report selector and move export, print and advanced exploration into the actions menu.
- Collapse identity and realtime details until requested.
- Present page help as compact disclosures across the admin.
- Use searchable selection for data-driven choices and event, tenant and property selectors. Keep short fixed choices native.
- Render page search above the application shell with an opaque, theme-aware panel.
- Test dialog focus, searchable selection, page search and the simplified analytics workflow.

## Dashboard customization

- Reorder widgets by dragging or using keyboard-accessible move controls.
- Set widget titles and grid widths, duplicate widgets, and remove them.
- Create custom metrics, line charts, bar charts, pie charts and tables from read-only SQL.
- Preview queries and configure data columns, chart height and color.
- Persist custom configurations with revision conflict protection.
- Validate widget configurations on the server and test layout operations.
