import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";

interface MarkdownViewProps {
  content: string;
  className?: string;
}

/**
 * Строгий allowlist схем URL для защиты от XSS (включая control-символы,
 * HTML-сущности вроде java&#x09;script:, vbscript:, data:, blob:).
 */
export function safeMarkdownUrlTransform(url: string): string {
  // Удаляем ASCII control-символы и пробелы, которые браузеры игнорируют при разборе схем URL.
  const stripped = url.replace(/[\u0000-\u0020\u007f]+/g, "");
  if (!stripped) {
    return "";
  }
  const lower = stripped.toLowerCase();
  if (lower.startsWith("https://") || lower.startsWith("http://") || lower.startsWith("mailto:")) {
    return url.trim();
  }
  // Относительные ссылки без схемы (якоря, пути, query).
  if (lower.startsWith("#") || lower.startsWith("/") || lower.startsWith("./") || lower.startsWith("../") || lower.startsWith("?")) {
    // Запрещаем protocol-relative //evil.example
    if (lower.startsWith("//")) {
      return "";
    }
    return url.trim();
  }
  // Если в первом сегменте нет двоеточия -- это относительный путь (например, docs/guide.md).
  const colonIdx = lower.indexOf(":");
  const slashIdx = lower.indexOf("/");
  if (colonIdx === -1 || (slashIdx !== -1 && slashIdx < colonIdx)) {
    return url.trim();
  }
  return "";
}

/**
 * Безопасный рендер Markdown через react-markdown + remark-gfm без rehype-raw:
 * сырые HTML-теги и <script> экранируются как обычный текст и никогда не исполняются.
 */
export function MarkdownView({ content, className }: MarkdownViewProps) {
  return (
    <div className={className ? `markdown-body ${className}` : "markdown-body"}>
      <ReactMarkdown remarkPlugins={[remarkGfm]} urlTransform={safeMarkdownUrlTransform}>
        {content || ""}
      </ReactMarkdown>
    </div>
  );
}
