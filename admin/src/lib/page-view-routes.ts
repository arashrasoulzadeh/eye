export function parsePageViewRoutes(text: string): string[] | null {
  const routes = text.split("\n").map((line) => line.trim()).filter(Boolean);
  if (routes.length > 50 || new Set(routes).size !== routes.length) return null;
  for (const route of routes) {
    if (route.length > 256 || !route.startsWith("/")) return null;
    if (route === "/") continue;
    const parts = route.slice(1).split("/");
    if (parts.length > 32 || parts.some((part) => !/^:[A-Za-z][A-Za-z0-9_]*$/.test(part) && !/^[A-Za-z0-9._~-]+$/.test(part))) return null;
  }
  return routes;
}
