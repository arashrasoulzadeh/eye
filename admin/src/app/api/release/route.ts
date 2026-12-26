import { connection } from "next/server";

// Read at runtime so the application build layer can be reused across releases.
export async function GET() {
  await connection();
  return Response.json({ release: process.env.EYE_RELEASE || "development" }, {
    headers: { "Cache-Control": "no-store" },
  });
}
