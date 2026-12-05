import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MarkdownView, safeMarkdownUrlTransform } from "./MarkdownView";

describe("MarkdownView XSS safety", () => {
  test("escapes raw script tags and blocks javascript:, encoded control-char javascript:, vbscript:, data:, and protocol-relative URLs", () => {
    const md = [
      "# Заголовок",
      "",
      "<script>alert(1)</script>",
      "",
      "[Опасная 1](javascript:alert(2))",
      "[Опасная 2](java&#x09;script:alert(3))",
      "[Опасная 3](vbscript:msgbox(1))",
      "[Опасная 4](data:text/html,<script>alert(4)</script>)",
      "[Опасная 5](//evil.example/phish)",
      "[Безопасная 1](https://example.com/docs)",
      "[Безопасная 2](#section-1)",
      "",
      "| Код | Статус |",
      "| --- | --- |",
      "| RISKINT-169 | OK |",
    ].join("\n");

    const html = renderToStaticMarkup(<MarkdownView content={md} />);
    expect(html).toContain("<h1>Заголовок</h1>");
    expect(html).toContain("RISKINT-169");
    expect(html).not.toContain("<script>");
    expect(html).not.toContain("javascript:");
    expect(html).not.toContain("java&#x9;script:");
    expect(html).not.toContain("vbscript:");
    expect(html).not.toContain("data:text/html");
    expect(html).not.toContain("//evil.example");
    expect(html).toContain('href="https://example.com/docs"');
    expect(html).toContain('href="#section-1"');

    expect(safeMarkdownUrlTransform("java\tscript:alert(1)")).toBe("");
    expect(safeMarkdownUrlTransform("mailto:team@example.com")).toBe("mailto:team@example.com");
  });
});
