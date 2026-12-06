type Source = { material_id: string; version: string; status: string };
type Question = { text: string; requirements: string[]; blocking: boolean; resolution?: string };
export interface Specification {
  requirements: Record<string, string>; questions?: Question[]; sources?: Source[]; editorial?: string[];
}
export interface Snapshot {
  previous_requirements?: Record<string, string>;
  task: string;
  revision: number;
  decision: { action: "approve" | "accept" | "return"; version: string; reviewer: string; reason?: string };
  requirements?: Specification;
  assignment?: { assignee: string; outcome: string; criterion: string; requirements: string[] };
  submission?: { result: string; check: string; id: string; actor: string; coverage?: Record<string, number> };
}

export function readSnapshot(text: string, id: string): Snapshot {
  const data = JSON.parse(text.slice(text.indexOf("\n\n") + 2)) as Snapshot;
  if (data.task !== id || !data.decision?.version ||
      !["approve", "accept", "return"].includes(data.decision.action) ||
      (data.decision.action === "approve" ? !data.requirements?.requirements : !data.assignment || !data.submission))
    throw new Error("Не удалось прочитать состав решения. Запросите актуальную версию в чате.");
  return data;
}

export function DecisionSummary({ data, closed }: { data: Snapshot; closed?: "draft" | "approved" }) {
  const { decision, requirements: spec, assignment, submission } = data;
  const effect = {
    approve: "После подтверждения эта версия станет утверждённой. По её требованиям можно будет выдавать поручения.",
    accept: "После подтверждения показанная сдача будет принята по указанному критерию.",
    return: "После подтверждения эта сдача вернётся исполнителю на доработку.",
  }[decision.action];
  return <>
    {!closed && <p className="review-effect">{effect}</p>}
    {spec && <>
      <h3>Требования этой версии</h3>
      <ul>{Object.entries(spec.requirements).map(([key, value]) => <li key={key}><strong>{key}</strong> · {value}
        {spec.editorial?.includes(key) && " (редакторская правка)"}
        {data.previous_requirements && data.previous_requirements[key] !== value &&
          <small>{key in data.previous_requirements ? "Ранее: " + data.previous_requirements[key] : "Новое требование"}</small>}</li>)}</ul>
      {Object.entries(data.previous_requirements ?? {}).filter(([key]) => !(key in spec.requirements))
        .map(([key, value]) => <p key={key}><strong>Снимается {key}</strong> · {value}</p>)}
      <h3>{spec.questions?.length && spec.questions.every(q => q.resolution) ? "Ответы по требованиям" : "Что нужно решить"}</h3>
      {spec.questions?.length ? <ol className="review-questions">{spec.questions.map((q, i) => <li key={i}>{q.text}
        <small>{q.requirements.join(", ")} · {q.resolution || (q.blocking ? "Требуется для реализации" : "Нужно уточнить")}</small></li>)}</ol>
        : <p>В этой версии вопросы не записаны.</p>}
      <h3>Основание решения</h3>
      {spec.sources?.length ? <ul>{spec.sources.map((s, i) => <li key={i}>{s.material_id} · {s.version} · {s.status}</li>)}</ul>
        : <p>К этой версии не приложены источники. Происхождение правила не подтверждено.</p>}
    </>}
    {assignment && submission && <>
      <h3>Поручение</h3><p>{assignment.outcome} · {assignment.assignee} · {assignment.requirements.join(", ")}</p>
      <h3>Критерий приёмки</h3><p>{assignment.criterion}</p>
      <h3>Сданный результат</h3><p>{submission.result}</p>
      <small>Сдача {submission.id} · Исполнитель {submission.actor}</small>
      {submission.coverage && <p>Проверенные редакции: {Object.entries(submission.coverage)
        .map(([requirement, revision]) => requirement + " (ред. " + revision + ")").join(", ")}</p>}
      <h3>Проверка</h3><p>{submission.check}</p>
      {decision.reason && <p>Причина возврата: {decision.reason}</p>}
    </>}
    {closed === "draft" && <p className="review-effect">Ответьте на вопросы в чате задачи. Агент внесёт согласованные правила в следующую версию.</p>}
  </>;
}
