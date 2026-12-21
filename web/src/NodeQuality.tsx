import { memo, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { getNodeQuality, type LoadPoint, type NodeQuality, type QualityReport } from "./api";
import { AMBER, LoadArea, TEAL } from "./charts";
import { fmtStamp } from "./format";
import { errMessage } from "./notify";
import { Skeleton } from "./ui";

function measure(value?: number | null, unit = "") {
  if (value == null || value < 0) return "—";
  return String(Number(value.toFixed(2))) + unit;
}

type Snapshot = { quality?: NodeQuality };

function useProbeHint() {
  const { t } = useTranslation();
  return (q?: Pick<NodeQuality, "method" | "issue" | "tcp_failed">) => [
    q?.method && t(`nodeQuality.${q.method}`),
    q?.issue && t(`nodeQuality.${q.issue}`, { defaultValue: t("serverLoad.noData") }),
    q?.tcp_failed && t("nodeQuality.tcpFailed"),
  ].filter(Boolean).join(" · ") || t("serverLoad.noData");
}

export function QualityStats({ quality: q }: Snapshot) {
  const { t } = useTranslation();
  const hint = useProbeHint()(q);
  const load = q?.capacity && q.capacity > 0 && q.channel != null ? 100 * q.channel / q.capacity : null;
  const rate = (v?: number) => v == null ? "—" : t("serverLoad.rate.m", { n: measure(v) });
  const tone = !q || q.health === 0 ? "text-ink-muted" : q.health >= 90 ? "text-emerald-600" : q.health >= 70 ? "text-amber-600" : q.health >= 50 ? "text-orange-600" : "text-danger";
  const stats = [
    ["loss", measure(q?.loss, "%")],
    ["latency", measure(q?.latency, " " + t("nodeQuality.ms"))],
    ["health", measure(q?.health, "/100")],
  ] as const;
  return (
    <dl data-rp-ui="quality" className="grid grid-cols-3 gap-3 rounded-xl bg-gray-50 px-3 py-2 text-xs sm:grid-cols-[2fr_1fr_1fr_1fr]">
      <div className="col-span-3 min-w-0 sm:col-span-1" title={t("nodeQuality.minute")}>
        <dt className="flex justify-between gap-1 text-ink-muted">
          {t("nodeQuality.channel")}
          {load != null && <bdi dir="ltr" className="font-medium tabular-nums text-ink">{measure(load, "%")}</bdi>}
        </dt>
        <dd className="flex flex-wrap gap-x-2 font-medium tabular-nums text-ink">
          <bdi data-rp-flow="rx" dir="ltr">↓ {rate(q?.rx_mbps)}</bdi>
          <bdi data-rp-flow="tx" dir="ltr">↑ {rate(q?.tx_mbps)}</bdi>
        </dd>
        {load != null && <dd className="my-1 h-1 overflow-hidden rounded-full bg-gray-200">
          <div className={`h-full rounded-full ${load >= 90 ? "bg-red-500" : load >= 70 ? "bg-amber-500" : "bg-emerald-500"}`} style={{ width: Math.min(100, load) + "%" }} />
        </dd>}
        {!!q?.capacity && <dd className="text-ink-muted">{t("nodeQuality.limit")} <bdi dir="ltr">{rate(q.capacity)}</bdi></dd>}
      </div>
      {stats.map(([key, value]) => (
        <div key={key} title={key === "health" ? undefined : hint} className="min-w-0 break-words">
          <dt className="text-ink-muted">{t(`nodeQuality.${key}`)}</dt>
          <dd className={`font-medium tabular-nums ${key === "health" ? tone : "text-ink"}`}>
            <bdi dir="ltr">{value}</bdi>
            {key === "health" && q?.health != null && q.health >= 0 && (
              <span aria-hidden className="hidden" data-rp-ui="health">
                <span data-rp-ui="bar" style={{ width: Math.min(100, q.health) + "%" }} />
              </span>
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}

export function QualityDetails({ quality: q }: Snapshot) {
  const probeHint = useProbeHint();
  const { t } = useTranslation();
  return (
    <section className="mb-5 grid gap-2 text-xs text-ink">
      <h3 className="text-sm font-medium">{t("nodeQuality.title")} · {q?.at ? fmtStamp(q.at) : t("serverLoad.noData")}</h3>
      <QualityStats quality={q} />
      <p className="text-ink-muted">{t("nodeQuality.hint")}</p>
      <p>{probeHint(q)}</p>
      {!!q?.reasons?.length && (
        <div>
          <h4 className="font-medium">{t("nodeQuality.reasons")}</h4>
          <ul className="flex flex-wrap gap-2 text-danger">
            {q.reasons.map((r) => (
              <li key={r}>{t(`nodeQuality.${r === "channel" ? "busy" : r}`, { defaultValue: r })} {q.deductions?.[r] != null && <bdi dir="ltr">−{q.deductions[r]}</bdi>}</li>
            ))}
          </ul>
        </div>
      )}
      <h4 className="font-medium">{t("nodeQuality.protocols")}</h4>
      {q?.protocols?.length ? (
        <dl className="grid gap-2 sm:grid-cols-2">
          {q.protocols.map(({ name, status, detail, traffic_at }) => (
            <div key={name} className="flex flex-wrap justify-between gap-1 rounded-lg border border-gray-200 p-2">
              <dt className="break-all">{t(`subs.ruleProto.${name}`, { defaultValue: name })}</dt>
              <dd>
                {detail && <span className="text-ink-muted">{t(`nodeQuality.${detail}`, { defaultValue: detail })} · </span>}
                <span className={status === "error" ? "text-danger" : status === "ok" ? "text-emerald-600" : "text-ink-muted"}>
                  {t(`nodeQuality.${status}`, { defaultValue: status })}
                </span>
              </dd>
              {!!traffic_at && <dd className="w-full text-ink-muted">{t("nodeQuality.traffic")} · {fmtStamp(traffic_at)}</dd>}
            </div>
          ))}
        </dl>
      ) : <p className="text-ink-muted">{t("serverLoad.noData")}</p>}
    </section>
  );
}

export function QualityTrends({ points, tick }: { points: LoadPoint[]; tick: (v: number) => string }) {
  const { t } = useTranslation();
  const data = points.map(({ t, health, loss, latency }) => ({
    t, health, loss, latency: latency != null && latency >= 0 ? latency : null,
  }));
  return (
    <div className="grid min-w-0 grid-cols-1 gap-5 sm:grid-cols-2">
      {(["health", "loss", "latency"] as const).map((key) => {
        const label = t(`nodeQuality.${key}`);
        const unit = key === "loss" ? "%" : key === "latency" ? " " + t("nodeQuality.ms") : "";
        const values = data.flatMap((p) => p[key] == null ? [] : [p[key]]);
        return (
          <section key={key} className={key === "health" ? "col-span-full min-w-0" : "min-w-0"}>
            <h3 className="text-sm font-medium text-ink">{label}</h3>
            {values.length ? (
              <>
                <p className="mb-3 text-xs tabular-nums text-ink-muted">
                  <bdi dir="ltr">{measure(Math.min(...values), unit)} – {measure(Math.max(...values), unit)}</bdi>
                </p>
                <LoadArea data={data} height={150} tick={tick} stamp={fmtStamp}
                  max={key === "health" ? 100 : undefined}
                  fmt={(v) => measure(v, unit)} axisWidth={key === "latency" ? 76 : 44}
                  series={[{ key, label, color: key === "health" ? TEAL : key === "loss" ? AMBER : "#7c3aed" }]}
                />
              </>
            ) : <p className="text-xs text-ink-muted">{t("serverLoad.noData")}</p>}
          </section>
        );
      })}
    </div>
  );
}

export const QualityNetwork = memo(function QualityNetwork({ nodeId }: { nodeId: number }) {
  const probeHint = useProbeHint();
  const { t } = useTranslation();
  const [report, setReport] = useState<QualityReport>();
  const [start, setStart] = useState(0);
  const [error, setError] = useState("");
  useEffect(() => {
    let live = true;
    let timer: number;
    async function refresh() {
      try {
        const result = await getNodeQuality(nodeId);
        if (live) {
          setReport(result);
          setError("");
        }
      } catch (e) {
        if (live) setError(errMessage(e));
      } finally {
        if (live) timer = window.setTimeout(refresh, 60_000);
      }
    }
    refresh();
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [nodeId]);

  if (!report) return error ? <p role="alert" className="text-danger">{error}</p> : <Skeleton className="mt-4 h-24" />;
  const { names, links, paths } = report;
  const ids = new Set(Object.keys(names ?? {}).map(Number));
  const pairs = new Map<string, QualityReport["links"][number]>();
  for (const link of links ?? []) {
    ids.add(link.from);
    ids.add(link.to);
    pairs.set(`${link.from}:${link.to}`, link);
  }
  const servers = [...ids];
  // Keep the selected server first and paginate origins on larger fleets.
  const columns = [nodeId, ...servers.filter(id => id !== nodeId)];
  const pageSize = 25;
  const offset = start < columns.length ? start : 0;
  const name = (id: number) => names?.[id] || "#" + id;
  const ms = " " + t("nodeQuality.ms");
  function metrics(from: number, to: number) {
    const link = pairs.get(`${from}:${to}`);
    if (!link) return "—";
    return (
      <div className="tabular-nums" title={probeHint(link.method || link.issue ? link : { method: "icmp" })}>
        <bdi dir="ltr" className="whitespace-nowrap">
          {measure(link.latency, ms)} · {measure(link.loss, "%")} · {measure(link.jitter, ms)}
        </bdi>
        {link.at > 0 && <div className="text-[11px] text-ink-muted">{fmtStamp(link.at)}</div>}
      </div>
    );
  }
  return (
    <section className="mt-5 grid min-w-0 grid-cols-1 gap-2 text-xs text-ink">
      {error && <p role="alert" className="text-danger">{error}</p>}
      <h3 className="text-sm font-medium">{t("nodeQuality.matrix")}</h3>
      <p className="text-ink-muted">{t("nodeQuality.direction")}</p>
      {columns.length > pageSize && (
        <select className="w-fit rounded-lg border border-gray-200 bg-transparent p-2" aria-label={t("nodeQuality.matrix")}
          value={offset} onChange={(e) => setStart(Number(e.target.value))}>
          {columns.map((id, i) => i % pageSize === 0 && (
            <option key={id} value={i}>{i+1}–{Math.min(columns.length,i+pageSize)} · {name(id)}</option>
          ))}
        </select>
      )}
      {servers.length > 1 ? (
        <div className="max-h-80 overflow-auto rounded-xl border border-gray-200 focus-visible:ring-2"
          dir="ltr" role="region" aria-label={t("nodeQuality.direction")} tabIndex={0}>
          <table data-rp-ui="table" className="w-full text-center" aria-label={t("nodeQuality.matrix")}>
            <thead className="sticky top-0 z-10 bg-gray-50">
              <tr>
                <th scope="col" className="sticky left-0 bg-gray-50 p-2">→</th>
                {columns.map((id) => <th key={id} scope="col" className="p-2"><bdi>{name(id)}</bdi></th>)}
              </tr>
            </thead>
            <tbody>
              {columns.slice(offset,offset+pageSize).map((from) => (
                <tr key={from} className="border-t border-gray-200">
                  <th scope="row" className="sticky left-0 max-w-32 break-words bg-gray-50 p-2"><bdi>{name(from)}</bdi></th>
                  {columns.map((to) => (
                    <td key={to} className="p-2">{from === to ? "×" : metrics(from, to)}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : <p>{t("serverLoad.noData")}</p>}
      <h3 className="mt-2 text-sm font-medium">{t("nodeQuality.paths")}</h3>
      {paths?.length ? paths.map(({ id, name: title, nodes, reverse, applying }) => (
        <section key={id} className="rounded-xl border border-gray-200 p-3">
          <h4 className="break-words font-medium">
            <bdi>{title}</bdi>
            {reverse && <> · {t("nodeQuality.reverse")}</>}
            {applying && <> · {t("nodeQuality.applying")}</>}
          </h4>
          <p className="mt-1 text-ink-muted">
            {t("nodeQuality.latency")} · {t("nodeQuality.loss")} · {t("nodeQuality.jitter")}
          </p>
          <ol className="divide-y divide-gray-100">
            {nodes.slice(1).map((to, i) => {
              const from = nodes[i];
              return (
                <li key={nodes.slice(0, i + 2).join(":")} className="flex flex-wrap justify-between gap-2 py-2">
                  <span dir="ltr" className="break-words"><bdi>{name(from)}</bdi> ({measure(report.health?.[from], "/100")}) → <bdi>{name(to)}</bdi> ({measure(report.health?.[to], "/100")})</span>
                  {metrics(from, to)}
                </li>
              );
            })}
          </ol>
        </section>
      )) : <p>{t("serverLoad.noData")}</p>}
    </section>
  );
});
