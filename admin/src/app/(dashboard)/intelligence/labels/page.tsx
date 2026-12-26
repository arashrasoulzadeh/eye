import { redirect } from "next/navigation";

export default function LegacyIntelligencePage() {
  redirect("/intelligence?tab=profiles");
}
