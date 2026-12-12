import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { ClaudeRoutes } from "./ClaudeRoutes";

const html = renderToStaticMarkup(<ClaudeRoutes />);
const text = (s: string) =>
  s.replaceAll("<!-- -->", "").replace(/<[^>]+>/g, "");
const items = [
  ...html
    .match(/<ol class="sr-only">(.*)<\/ol>/)![1]
    .matchAll(/<li>(.*?)<\/li>/g),
].map((m) => text(m[1]));

describe("ClaudeRoutes", () => {
  it("is a diagram figure named claude-routes", () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/);
    expect(html).toContain('data-diagram="claude-routes"');
    expect(html).toContain("How Claude reaches Nibfin");
  });

  it("lists the six nodes", () => {
    expect(items.map((item) => item.split(":")[0])).toEqual([
      "Claude Code plugin",
      "Claude connector",
      "Your own terminal",
      "gh nibfin on this machine",
      "Nibfin MCP",
      "Relay on your Linux station",
    ]);
  });
});
