import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  getBilling, getSubServerChoices, listUsersBrief, previewSubLayout, SUB_PROTOS,
  type ClashAutoGroup, type SubLayout, type SubLayoutClient, type SubLayoutItem,
} from "./api";
import { validClashAutoGroups } from "./ClashAutoGroupsCard";
import {
  Button, Checkbox, IconButton, IconChevron, IconPlus, IconTrash, Panel, Select, TextInput, ToggleRow,
} from "./ui";

type Choice = { id: number; name: string };
type App = Exclude<SubLayoutClient, "">;

function duplicate(layouts: SubLayout[], row: SubLayout) {
  return layouts.some((other) => other !== row && other.plan_id === row.plan_id && other.client === row.client);
}

export function validSubLayouts(layouts: SubLayout[]) {
  return layouts.length <= 100 && layouts.every((row) => row.items.length <= 512 && row.name.trim() && !duplicate(layouts, row));
}

function key(item: SubLayoutItem) {
  return item.kind + ":" + (item.kind === "auto" ? item.group : item.id);
}

function source(kind: SubLayoutItem["kind"], id: number, group = ""): SubLayoutItem {
  return { kind, id, group, hidden: false, hide_protocols: [], label: "" };
}

export function SubLayoutsCard({ layouts, groups, onChange }: {
  layouts: SubLayout[];
  groups: ClashAutoGroup[];
  onChange: (layouts: SubLayout[]) => void;
}) {
  const { t } = useTranslation();
  const [selected, setSelected] = useState(0);
  const [plans, setPlans] = useState<Choice[]>([]);
  const [users, setUsers] = useState<Choice[]>([]);
  const [servers, setServers] = useState<Choice[]>([]);
  const [external, setExternal] = useState<Choice[]>([]);
  const [agents, setAgents] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [user, setUser] = useState("");
  const [app, setApp] = useState<App>("clash");
  const [agent, setAgent] = useState("");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ request: string; items?: string[]; error?: string }>();
  const drag = useRef<string | null>(null);
  const active = layouts.length > 0;
  useEffect(() => {
    if (!active) return;
    let live = true;
    setError("");
    const fail = (e: unknown) => { if (live) setError(String(e)); };
    getBilling().then(({ plans }) => { if (live) setPlans(plans ?? []); }).catch(fail);
    listUsersBrief().then((rows) => { if (live) setUsers(rows ?? []); }).catch(fail);
    getSubServerChoices().then((data) => {
      if (!live) return;
      setServers(data.servers ?? []);
      setExternal(data.external ?? []);
      setAgents(data.apps ?? {});
    }).catch(fail);
    return () => { live = false; };
  }, [active]);

  const apps = [
    { value: "clash", label: "Clash" },
    { value: "singbox", label: "sing-box" },
    { value: "shadowrocket", label: "Shadowrocket" },
    { value: "links", label: t("layouts.links") },
    { value: "xray", label: "Xray" },
    ...Object.keys(agents).sort().map((value) => ({ value, label: value.slice(4) })),
  ];
  const examples: Record<string, string> = {
    links: "v2rayNG", clash: "mihomo/1.19.34", shadowrocket: "Shadowrocket",
    singbox: "sing-box", xray: "Streisand/1.6.62", ...agents,
  };
  const clients = [{ value: "", label: t("layouts.allClients") }, ...apps];
  const index = Math.min(selected, layouts.length - 1);
  const row = layouts[index];
  const patch = (change: Partial<SubLayout>) =>
    onChange(layouts.map((layout, i) => i === index ? { ...layout, ...change } : layout));
  const add = () => {
    const scopes = [0, ...plans.map((p) => p.id)].flatMap((plan_id) =>
      clients.map(({ value }) => ({ plan_id, client: value as SubLayoutClient })));
    const scope = scopes.find((s) => !layouts.some((l) => l.plan_id === s.plan_id && l.client === s.client));
    setSelected(layouts.length);
    onChange([...layouts, {
      name: t("layouts.name") + " " + (layouts.length + 1), plan_id: 0, client: "",
      ...scope, hide_offline: false, items: [],
    }]);
  };

  const names = new Map<string, string>();
  const items = [...(row?.items ?? [])];
  const seen = new Set(items.map(key));
  function include(item: SubLayoutItem, name: string) {
    const id = key(item);
    names.set(id, name || "#" + item.id);
    if (!seen.has(id)) items.push(item);
    seen.add(id);
  }
  for (const g of groups) {
    if (g.name.trim()) include(source("auto", 0, g.name.trim()), g.name.trim());
  }
  for (const s of servers) include(source("server", s.id), s.name);
  for (const e of external) include(source("external", e.id), e.name);
  const move = (from: number, to: number) => {
    if (from < 0 || from === to || to < 0 || to >= items.length) return;
    const next = [...items];
    next.splice(to, 0, ...next.splice(from, 1));
    patch({ items: next });
  };
  const draft = { layouts, groups, client: app, user_id: Number(user), user_agent: agent.trim() };
  const request = JSON.stringify(draft);
  const preview = async () => {
    setBusy(true);
    setResult(undefined);
    try {
      const data = await previewSubLayout(draft);
      setResult({ request, items: data.items ?? [] });
    } catch (e) {
      setResult({ request, error: String(e) });
    } finally {
      setBusy(false);
    }
  };
  const planName = (id: number) => id ? plans.find((p) => p.id === id)?.name || "#" + id : t("layouts.allPlans");
  const planIds = new Set([0, ...plans.map((p) => p.id), ...layouts.map((l) => l.plan_id)]);
  return (
    <Panel title={t("layouts.title")} pad bodyClassName="space-y-3"
      aside={<Button disabled={layouts.length >= 100} onClick={add}><IconPlus /> {t("common.add")}</Button>}>
      <p className="text-sm text-muted">{t("layouts.hint")}</p>
      {row && <>
        {error && <p role="alert" className="text-sm text-rose-500">{error}</p>}
        <div className="flex items-center gap-2">
          <Select className="min-w-0 flex-1" value={String(index)} onChange={(v) => setSelected(Number(v))}
            data={layouts.map((l, i) => ({
              value: String(i),
              label: [!l.name.trim() || duplicate(layouts, l) ? "⚠" : "", l.name, planName(l.plan_id),
                clients.find((c) => c.value === l.client)?.label].filter(Boolean).join(" · "),
            }))} />
          <IconButton title={t("common.delete")} color="red" onClick={() => {
            setSelected(Math.max(0, index - 1));
            onChange(layouts.filter((_, i) => i !== index));
          }}><IconTrash /></IconButton>
        </div>
        <div className="grid gap-2 sm:grid-cols-3">
          <TextInput label={t("layouts.name")} value={row.name} onChange={(name) => patch({ name })} />
          <Select label={t("layouts.plan")} value={String(row.plan_id)}
            data={Array.from(planIds, (id) => ({ value: String(id), label: planName(id) }))}
            onChange={(v) => patch({ plan_id: Number(v) })} />
          <Select label={t("layouts.app")} value={row.client} data={clients}
            onChange={(v) => patch({ client: v as SubLayoutClient })} />
        </div>
        {!validSubLayouts(layouts) && <p role="alert" className="text-sm text-rose-500">{t("layouts.invalid")}</p>}
        <ToggleRow label={t("subs.hideOffline")} checked={row.hide_offline}
          onChange={(hide_offline) => patch({ hide_offline })} />
        <TextInput label={t("layouts.minHealth")} inputMode="numeric" placeholder="0"
          value={String(row.min_health || "")} onChange={(value) => {
            if (/^\d*$/.test(value) && Number(value) <= 100) patch({ min_health: Number(value) });
          }} />
        <ToggleRow label={t("layouts.hideFailedProtocols")} checked={row.hide_failed_protocols ?? false}
          onChange={(hide_failed_protocols) => patch({ hide_failed_protocols })} />
        <p className="text-sm text-muted">{t("layouts.qualityHint")}</p>
        <div className="space-y-2">
          {items.map((item, i) => {
            const id = key(item);
            const name = names.get(id) ?? (item.group || "#" + item.id);
            const hidden = item.hide_protocols ?? [];
            const edit = (change: Partial<SubLayoutItem>) =>
              patch({ items: items.map((it, j) => i === j ? { ...it, ...change } : it) });
            return (
              <div key={id} className="rounded-xl border border-brand-600/15 p-2"
                onDragOver={(e) => { if (drag.current) e.preventDefault(); }}
                onDrop={(e) => {
                  if (!drag.current) return;
                  e.preventDefault();
                  move(items.findIndex((it) => key(it) === drag.current), i);
                  drag.current = null;
                }}>
                <div className="flex flex-wrap items-center gap-2">
                  <span draggable className="cursor-grab select-none text-xl text-muted"
                    onDragStart={(e) => {
                      drag.current = id;
                      e.dataTransfer.setData("text/plain", id);
                      e.dataTransfer.effectAllowed = "move";
                    }}
                    onDragEnd={() => { drag.current = null; }}>⠿</span>
                  <IconButton title={t("subs.ruleUp")} disabled={!i} onClick={() => move(i, i - 1)}>
                    <IconChevron className="rotate-180" />
                  </IconButton>
                  <IconButton title={t("subs.ruleDown")} disabled={i === items.length - 1} onClick={() => move(i, i + 1)}>
                    <IconChevron />
                  </IconButton>
                  <div className="min-w-28 flex-1 truncate text-sm">
                    <div className="text-xs text-muted">{t(`layouts.${item.kind}`)}</div>
                    <bdi className={item.hidden ? "text-muted line-through" : ""}>{name}</bdi>
                  </div>
                  <TextInput className="w-full sm:w-40" ariaLabel={t("layouts.alias") + " · " + name}
                    placeholder={t("layouts.alias")} value={item.label ?? ""} onChange={(label) => edit({ label })} />
                  <Checkbox label={t("layouts.visible")} checked={!item.hidden} onChange={(v) => edit({ hidden: !v })} />
                  {!names.has(id) && <IconButton title={t("common.delete")} color="red"
                    onClick={() => patch({ items: items.filter((_, j) => i !== j) })}><IconTrash /></IconButton>}
                </div>
                {item.kind === "server" && !item.hidden && (
                  <details className="mt-1 text-xs text-muted">
                    <summary className="cursor-pointer">{t("layouts.protocols")} · {hidden.length}</summary>
                    <div className="mt-2 grid grid-cols-2 gap-2 sm:grid-cols-3">
                      {SUB_PROTOS.map((p) => <Checkbox key={p} label={p} checked={hidden.includes(p)}
                        onChange={(v) => edit({ hide_protocols: v ? [...hidden, p] : hidden.filter((x) => x !== p) })} />)}
                    </div>
                  </details>
                )}
              </div>
            );
          })}
        </div>
        <div className="grid items-end gap-2 border-t border-brand-600/10 pt-3 sm:grid-cols-2">
          <Select label={t("layouts.user")} searchable value={user} placeholder={t("layouts.user")}
            data={users.map((u) => ({ value: String(u.id), label: u.name + " · #" + u.id }))} onChange={setUser} />
          <Select label={t("layouts.app")} value={app} data={apps} onChange={(v) => { setApp(v as App); setAgent(""); }} />
          <TextInput label={t("subs.ruleField.user_agent")} value={agent} onChange={setAgent}
            placeholder={examples[app]} />
          <Button loading={busy} disabled={!user || !validSubLayouts(layouts) || !validClashAutoGroups(groups)}
            onClick={preview}>{t("layouts.preview")}</Button>
        </div>
        {result?.request === request && (result.error
          ? <p role="alert" className="text-sm text-rose-500">{result.error}</p>
          : <ol className="max-h-64 list-inside list-decimal overflow-auto text-sm">
              {result.items?.length ? result.items.map((name, i) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: preview names can repeat and results are replaced together.
                <li key={i}><bdi>{name}</bdi></li>
              )) : <li className="list-none text-muted">{t("layouts.empty")}</li>}
            </ol>)}
      </>}
    </Panel>
  );
}
