import { cookies } from "next/headers";
import { NextRequest, NextResponse } from "next/server";

const BACKEND = process.env.BACKEND_URL || "http://localhost:8080";

// Stream without buffering, preserving the admin session authentication and
// request cancellation used by the live-events proxy.
export async function GET(req: NextRequest) {
  const jar = await cookies();
  const key = jar.get("admin_key")?.value;
  const session = jar.get("admin_session")?.value;
  if ((!key && !session) || (jar.get("admin_email")?.value && !session)) {
    return NextResponse.json({ error: "not authenticated" }, { status: 401 });
  }

  const params = new URLSearchParams({ tenant_id: req.nextUrl.searchParams.get("tenant_id") || "" });
  const committed = req.nextUrl.searchParams.get("mode") === "committed";
  if (committed) params.set("mode", "committed");
  const res = await fetch(`${BACKEND}/live-counters?${params}`, {
    headers: session ? { "x-admin-session": session } : { "x-admin-key": key! },
    signal: req.signal,
  });

  // An old replica may ignore mode=committed. Do not silently display its
  // process-local admission count as a committed count during a rollout.
  if (committed && res.ok && res.headers.get("x-eye-live-mode") !== "committed-count-v1") {
    await res.body?.cancel();
    return NextResponse.json({ error: "committed counters unavailable" }, { status: 503 });
  }
  if (!res.ok) {
    await res.body?.cancel();
    return NextResponse.json({ error: "live counters unavailable" }, { status: res.status });
  }

  return new NextResponse(res.body, {
    status: res.status,
    headers: {
      "content-type": "text/event-stream",
      "cache-control": "no-cache",
      "x-accel-buffering": "no",
      ...(committed ? { "x-eye-live-mode": "committed-count-v1" } : {}),
    },
  });
}
