import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  ApiError, type CdnCascade, type CdnCheck, type CdnDraft, type NodeView,
  checkCdnCascade, deleteCdnCascade, listCdnCascades, previewCdnCascade, saveCdnCascade,
} from "./api";
import { nodeState, serverName } from "./NodeStatus";
import { errMessage, notifySuccess } from "./notify";
import { Button, CenterLoader, Modal, Select, Switch, Textarea, TextInput, useConfirm } from "./ui";

const details = ["entry", "exit", "bridge", "domain", "path", "extra", "decoy", "certificate", "conflict", "provider", "locked", "loop", "agent"] as const;

function editable({ lane_id, inbound_id, created_at, ...fields }: CdnCascade) {
  return fields;
}

function pretty(raw: string) {
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw;
  }
}

export function CdnCascadeDialog({ nodes, onClose }: { nodes: NodeView[]; onClose: () => void }) {
  const { t } = useTranslation();
  const { confirm, confirmNode } = useConfirm();
  const [items, setItems] = useState<CdnCascade[] | null>(null);
  const [presets, setPresets] = useState<Record<string, string>>({});
  const [draft, setDraft] = useState<CdnDraft | null>(null);
  const [checks, setChecks] = useState<Record<number, CdnCheck>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [valid, setValid] = useState(false);

  useEffect(() => {
    let active = true;
    listCdnCascades().then(({ cascades, presets }) => {
      if (!active) return;
      setItems(cascades ?? []);
      setPresets(presets);
    }).catch(e => { if (active) setError(errMessage(e)); });
    return () => { active = false; };
  }, []);

  const node = (id: number) => nodes.find(n => n.id === id);
  const label = (id: number) => {
    const n = node(id);
    return n ? [serverName(n), n.country, nodeState(n).label].filter(Boolean).join(" · ") : "#"+id;
  };
  const entry = draft && node(draft.entry_node_id);
  const preset = (provider: string) => pretty(presets[provider] ?? "");
  const change = (next: CdnDraft | null) => {
    setError("");
    setValid(false);
    setDraft(next);
  };
  const create = () => change({
    name: "CDN XHTTP", provider: "beget", entry_node_id: -1, exit_node_id: -1,
    cdn_host: "", path: "", bridge: "vision", decoy_template: "",
    strict_egress: true, hide_direct: true, enabled: true, xhttp_extra: preset("beget"),
  });

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setError("");
    setValid(false);
    try {
      await action();
    } catch (e) {
      const code = e instanceof ApiError && details.find(key => key === e.args?.detail);
      setError(code ? t(`cdn.${code}`) : errMessage(e));
    } finally {
      setBusy(false);
    }
  }

  async function probe(id: number) {
    let result: CdnCheck;
    try {
      result = await checkCdnCascade(id);
    } catch (e) {
      result = { status: 0, ok: false, message: errMessage(e) };
    }
    setChecks(prev => ({ ...prev, [id]: result }));
  }

  function verdict({ status, ok, message }: CdnCheck) {
    const hint = ok ? t("cdn.valid") : status === 502 ? t("cdn.front")
      : status === 413 || status === 405 ? t("cdn.method") : status ? t("cdn.unexpected") : t("cdn.timeout");
    return <p role="status" className={ok ? "text-emerald-500" : "text-rose-500"}>
      {!ok && status > 0 && `HTTP ${status} · `}{hint} {message}
    </p>;
  }

  async function submit(d: CdnDraft, preview: boolean) {
    if (d.entry_node_id < 0) return setError(t("cdn.entry"));
    if (d.exit_node_id < 0) return setError(t("cdn.exit"));
    if ((preview || d.enabled) && entry?.cert_self_signed) return setError(t("cdn.certificate"));
    const body = { ...d, cdn_host: d.cdn_host.trim(), path: d.path.trim(), xhttp_extra: d.xhttp_extra.trim() };
    if (!body.cdn_host) return setError(t("cdn.domain"));
    if (body.path && (!body.path.startsWith("/") || body.path.length < 17)) return setError(t("cdn.path"));
    if (body.xhttp_extra) {
      try {
        const value = JSON.parse(body.xhttp_extra);
        if (!value || typeof value !== "object" || Array.isArray(value)) return setError(t("cdn.extra"));
      } catch {
        return setError(t("cdn.extra"));
      }
    }
    if (preview) {
      const { cascade } = await previewCdnCascade(body);
      setDraft({ ...body, path: cascade.path, xhttp_extra: pretty(cascade.xhttp_extra) });
      setValid(true);
      return;
    }
    const { cascade } = await saveCdnCascade(body);
    setItems(prev => [cascade, ...(prev ?? []).filter(c => c.id !== cascade.id)]);
    change(null);
    notifySuccess(t("common.saved"));
    if (cascade.enabled) await probe(cascade.id);
  }

  async function remove(c: CdnCascade) {
    if (await confirm({ title: t("common.delete"), body: t("cdn.remove", { host: c.cdn_host }), confirmLabel: t("common.delete") })) {
      await run(async () => {
        await deleteCdnCascade(c.id);
        setItems(prev => prev?.filter(item => item.id !== c.id) ?? []);
      });
    }
  }

  const choose = (d: CdnDraft, key: "entry_node_id" | "exit_node_id") => {
    const incoming = key === "entry_node_id";
    const other = incoming ? d.exit_node_id : d.entry_node_id;
    const data = nodes.filter(n => n.id === d[key] || (n.enabled && !n.is_local && n.joined && n.id !== other &&
      (!incoming || !items?.some(c => c.entry_node_id === n.id))))
      .map(n => ({ value: String(n.id), label: label(n.id) }));
    return <Select disabled={!!d.id} label={t(incoming ? "cdn.entryNode" : "cdn.exitNode")}
      placeholder={t("common.select")} data={data} value={d[key] < 0 ? "" : String(d[key])}
      onChange={v => change({ ...d, [key]: Number(v) })} />;
  };

  return <>
    <Modal open onClose={onClose} title={t("cdn.title")} size="lg">
      <fieldset disabled={busy} aria-busy={busy} className="min-w-0 space-y-3 text-sm">
        {draft ? <>
          <div className="grid gap-3 sm:grid-cols-2">
            {choose(draft, "entry_node_id")}
            {choose(draft, "exit_node_id")}
            <Select label={t("cdn.via")} disabled={!!draft.id} value={draft.bridge}
              data={["vision","reality","hysteria2"].map(value => ({ value, label: value }))}
              onChange={bridge => change({ ...draft, bridge })} />
            <Select label={t("cdn.profile")} value={draft.provider}
              data={[{value:"beget",label:"Beget CDN · cookie (x_data)"},{value:"yandex",label:"Yandex CDN · header"},{value:"custom",label:t("cdn.custom")}]}
              onChange={provider => change({ ...draft, provider, xhttp_extra: provider === "custom" ? draft.xhttp_extra : preset(provider) })} />
          </div>
          {draft.id && <p className="text-xs text-ink-muted">{t("cdn.locked")}</p>}
          <div className="rounded-lg bg-brand/10 p-3 text-xs space-y-1">
            <p dir="ltr" className="break-all">Origin / SNI · HTTPS · {entry?.host || "—"}:443 · decoy {draft.decoy_template || entry?.decoy_template || "—"}</p>
            <p>{t("cdn.hint")}</p>
            <p className="text-amber-500">{t("cdn.scope")}</p>
            {entry?.cert_self_signed && <p className="text-rose-500">{t("cdn.certificate")}</p>}
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <TextInput label={t("cdn.host")+" · 443"} placeholder="cdn.example.org" value={draft.cdn_host} onChange={cdn_host => change({ ...draft, cdn_host })} />
            <TextInput label={t("cdn.route")} value={draft.path} onChange={path => change({ ...draft, path })} />
          </div>
          <TextInput label={t("cdn.name")} value={draft.name} onChange={name => change({ ...draft, name })} />
          <div dir="ltr"><Textarea mono rows={6} label="XHTTP extra · JSON · packet-up · GET" value={draft.xhttp_extra}
            onChange={xhttp_extra => change({ ...draft, xhttp_extra })} /></div>
          {(["hide_direct", "strict_egress", "enabled"] as const).map(key => {
            const title = key === "enabled" ? t("common.enabled") : t(`cdn.${key}`);
            return <div key={key} className="flex items-center gap-2">
              <Switch label={title} checked={draft[key]} onChange={v => change({ ...draft, [key]: v })} />
              <span>{title}</span>
            </div>;
          })}
          <p className="text-xs text-amber-500">{t("cdn.incy")}</p>
          {valid && <p role="status" className="text-emerald-500">{t("cdn.valid")}</p>}
          <div className="flex flex-wrap justify-end gap-2">
            <Button variant="outline" color="gray" onClick={() => change(null)}>{t("common.cancel")}</Button>
            <Button variant="outline" onClick={() => run(() => submit(draft,true))}>{t("cdn.preview")}</Button>
            <Button onClick={() => run(() => submit(draft,false))}>{t(draft.id ? "common.save" : "common.create")}</Button>
          </div>
        </> : items ? <>
          <Button onClick={create}>{t("common.create")}</Button>
          {items.map(c => <div key={c.id} className="space-y-2 rounded-lg border border-line p-3">
            <p className="font-semibold">{c.name} · {c.provider} · {c.enabled ? t("common.enabled") : t("status.disabled")}</p>
            <p dir="ltr" className="break-all font-mono text-xs">https://{c.cdn_host}{c.path}</p>
            <p className="text-xs">{label(c.entry_node_id)} → {c.bridge} → {label(c.exit_node_id)}</p>
            {c.enabled && checks[c.id] && verdict(checks[c.id])}
            <div className="flex flex-wrap gap-2">
              <Button size="sm" variant="outline" disabled={!c.enabled} onClick={() => run(() => probe(c.id))}>{t("cdn.probe")}</Button>
              <Button size="sm" variant="outline" color="gray" onClick={() => change({...editable(c), xhttp_extra: pretty(c.xhttp_extra)})}>{t("common.edit")}</Button>
              <Button size="sm" variant="outline" color="red" onClick={() => remove(c)}>{t("common.delete")}</Button>
            </div>
          </div>)}
          <p className="text-xs text-ink-muted">{t("cdn.verify")}</p>
        </> : !error && <CenterLoader />}
        {busy && <p role="status">{t("common.loading")}</p>}
        {error && <p role="alert" className="text-rose-500">{error}</p>}
      </fieldset>
    </Modal>
    {confirmNode}
  </>;
}
