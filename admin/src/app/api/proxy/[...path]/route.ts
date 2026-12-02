import { cookies } from "next/headers";
import { NextRequest, NextResponse } from "next/server";

const BACKEND = process.env.BACKEND_URL || "http://localhost:8080";

async function forward(req: NextRequest, path: string[]) {
  const started = performance.now();
  const jar = await cookies();
  const key = jar.get("admin_key")?.value;
  const session = jar.get("admin_session")?.value;
  const email = jar.get("admin_email")?.value;
  if (!key && !session) {
    return NextResponse.json({ error: "not authenticated" }, { status: 401 });
  }

  const search = req.nextUrl.search;
  const url = `${BACKEND}/${path.join("/")}${search}`;
  const init: RequestInit = {
    method: req.method,
    headers: { ...(key && !session ? { "x-admin-key": key } : {}), ...(session ? { "x-admin-session": session } : {}), ...(email ? { "x-admin-email": email } : {}), "content-type": "application/json" },
  };
  if (req.method !== "GET" && req.method !== "DELETE" && req.method !== "HEAD") {
    init.body = await req.text();
  }

  const res = await fetch(url, init);
  const disposition = res.headers.get("content-disposition");
  if (res.ok && disposition && path.join("/") === "intelligence/users") {
    return new NextResponse(res.body, {
      headers: {
        "content-type": res.headers.get("content-type") || "text/csv",
        "content-disposition": disposition,
        "cache-control": "no-store",
      },
    });
  }
  const text = res.status === 204 || res.status === 304 ? null : await res.text();
  const response = new NextResponse(text, {
    status: res.status,
    headers: { "content-type": res.headers.get("content-type") || "application/json" },
  });
  const cacheControl = res.headers.get("cache-control");
  if (cacheControl) response.headers.set("cache-control", cacheControl);
  const backendMs = (performance.now() - started).toFixed(1);
  response.headers.set("server-timing", `backend;dur=${backendMs}`);
  response.headers.set("x-eye-backend-ms", backendMs);
  return response;
}

export async function GET(req: NextRequest, { params }: { params: Promise<{ path: string[] }> }) {
  return forward(req, (await params).path);
}
export async function POST(req: NextRequest, { params }: { params: Promise<{ path: string[] }> }) {
  return forward(req, (await params).path);
}
export async function DELETE(req: NextRequest, { params }: { params: Promise<{ path: string[] }> }) {
  return forward(req, (await params).path);
}

export async function PUT(req: NextRequest, { params }: { params: Promise<{ path: string[] }> }) {
  return forward(req, (await params).path);
}
