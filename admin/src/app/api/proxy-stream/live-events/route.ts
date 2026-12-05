import { cookies } from "next/headers";
import { NextRequest, NextResponse } from "next/server";

const BACKEND = process.env.BACKEND_URL || "http://localhost:8080";

export async function GET(req: NextRequest) {
  const jar = await cookies();
  const key = jar.get("admin_key")?.value;
  const session = jar.get("admin_session")?.value;
  if ((!key && !session) || (jar.get("admin_email")?.value && !session)) {
    return NextResponse.json({ error: "not authenticated" }, { status: 401 });
  }
  const durable = req.nextUrl.searchParams.get("mode") === "durable";
  const headers = new Headers(session ? { "x-admin-session": session } : { "x-admin-key": key! });
  const checkpoint = req.headers.get("last-event-id");
  if (durable && checkpoint) headers.set("Last-Event-ID", checkpoint);
  const res = await fetch(`${BACKEND}/live-events${req.nextUrl.search}`, {
    headers,
    signal: req.signal,
  });

  const acknowledgedMode = res.headers.get("x-eye-live-mode");
  const checkpointVersion = res.headers.get("x-eye-live-checkpoint-version");
  const verified = acknowledgedMode === "durable-events-v1" && checkpointVersion === "2";
  // EventSource does not expose HTTP status to its error listener. Only a
  // confirmed durable backend may report a terminal missing-session event.
  if (durable && res.status === 404 && verified) {
    await res.body?.cancel();
    return new NextResponse('event: reset-required\ndata: {"reason":"session_unavailable","events":[]}\n\n', {
      headers: { "content-type": "text/event-stream", "cache-control": "no-cache", "x-eye-live-mode": "durable-events-v1", "x-eye-live-checkpoint-version": "2" },
    });
  }
  if (durable && res.ok && !verified) {
    await res.body?.cancel();
    return NextResponse.json({ error: "durable live events unavailable" }, { status: 503 });
  }
  return new NextResponse(res.body, {
    status: res.status,
    headers: {
      "content-type": "text/event-stream",
      "cache-control": "no-cache",
      connection: "keep-alive",
      "x-accel-buffering": "no",
      ...(acknowledgedMode ? { "x-eye-live-mode": acknowledgedMode } : {}),
      ...(checkpointVersion ? { "x-eye-live-checkpoint-version": checkpointVersion } : {}),
    },
  });
}