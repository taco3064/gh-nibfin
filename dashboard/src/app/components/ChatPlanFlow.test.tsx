import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { ChatPlanFlow } from "./ChatPlanFlow";

const html = renderToStaticMarkup(<ChatPlanFlow />);
const text = (s: string) =>
  s.replaceAll("<!-- -->", "").replace(/<[^>]+>/g, "");
const items = [
  ...html
    .match(/<ol class="sr-only">(.*)<\/ol>/)![1]
    .matchAll(/<li>(.*?)<\/li>/g),
].map((m) => text(m[1]));

describe("ChatPlanFlow", () => {
  it("is a diagram figure named chat-plan", () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/);
    expect(html).toContain('data-diagram="chat-plan"');
    expect(html).toContain("Plan and publish in a chat");
  });

  it("lists the six steps in order", () => {
    expect(items.map((item) => item.split(":")[0])).toEqual([
      "Discuss",
      "Investigate",
      "Decide",
      "Edit the Proposal",
      "Confirm the manifest",
      "Publish",
    ]);
  });
});
