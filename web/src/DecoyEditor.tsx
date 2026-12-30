import { type ChangeEvent, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  type DecoyMode,
  type DecoySite,
  type DecoyView,
  getServerDecoy,
  setServerDecoy,
  uploadDecoyArchive,
} from "./api";
import { fmtBytes } from "./format";
import { decoyLabel } from "./GeneralSettings";
import { useAction, useDirtyForm } from "./hooks";
import { errMessage, notifyError, notifySuccess } from "./notify";
import { TabSaveBar } from "./ServerDialogParts";
import {
  Button,
  CenterLoader,
  Section,
  SegmentedControl,
  Select,
  SettingRow,
  TextInput,
} from "./ui";

// How often the tab looks at how the server is getting on with the site: a node takes a
// change on its next sync, and an uploaded site has to reach it first.
const POLL_MS = 5000;

const PROBLEMS = ["archive", "noIndex", "dirMissing", "dirDenied", "dirForbidden", "proxy"] as const;
type ProblemCode = (typeof PROBLEMS)[number];
const isProblem = (code: string): code is ProblemCode =>
  (PROBLEMS as readonly string[]).includes(code);

type Draft = { template: string; site: DecoySite };

// DecoyEditor is the decoy tab of a server's settings (0 = the master): one of the
// bundled templates, or the operator's own site — a ZIP, a directory, a reverse proxy.
export function DecoyEditor({ serverId, onSaved }: { serverId: number; onSaved: () => void }) {
  const { t } = useTranslation();
  const [view, setView] = useState<DecoyView | null>(null);
  const form = useDirtyForm<Draft>({ template: "", site: { mode: "" } });
  const { run, isBusy } = useAction();
  const fileRef = useRef<HTMLInputElement>(null);

  // biome-ignore lint/correctness/useExhaustiveDependencies: form is redefined every render; the poll must not reload the draft
  useEffect(() => {
    let alive = true;
    getServerDecoy(serverId)
      .then((v) => {
        if (!alive) return;
        setView(v);
        form.load({ template: v.template, site: v.site });
      })
      .catch((e) => notifyError(errMessage(e)));
    // Only the status is taken: what is being typed stays.
    const id = setInterval(() => {
      getServerDecoy(serverId)
        .then((v) => alive && setView(v))
        .catch(() => {});
    }, POLL_MS);
    return () => {
      alive = false;
      clearInterval(id);
    };
  }, [serverId]);

  if (!view) return <CenterLoader />;

  const { template, site } = form.draft;
  const patch = (p: Partial<DecoySite>) => form.setDraft({ template, site: { ...site, ...p } });

  const upload = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.currentTarget.files?.[0];
    e.currentTarget.value = ""; // the same file can be picked again
    if (!file) return;
    run(
      async () => {
        const up = await uploadDecoyArchive(file);
        patch({ archive: up.archive, archive_name: up.archive_name, archive_size: up.archive_size });
      },
      { key: "upload" },
    );
  };

  const save = () =>
    run(
      async () => {
        const v = await setServerDecoy(serverId, template, site);
        setView(v);
        form.load({ template: v.template, site: v.site });
        notifySuccess(t("decoySite.saved"));
        onSaved();
      },
      { key: "save" },
    );

  const incomplete =
    (site.mode === "archive" && !site.archive) ||
    (site.mode === "dir" && !site.dir?.trim()) ||
    (site.mode === "proxy" && !site.proxy?.trim());

  const problem = view.problem;
  // The state is that of the saved site, so it is not shown under another choice.
  const own = form.saved.site.mode !== "" && form.saved.site.mode === site.mode;
  const status = !own
    ? null
    : view.state === "old_agent"
      ? { tone: "text-warning", text: t("decoySite.oldAgent") }
      : view.state === "pending"
        ? { tone: "text-ink-muted", text: t("decoySite.pending") }
        : problem
          ? {
              tone: "text-warning",
              text: isProblem(problem.code) ? t(`decoySite.problem.${problem.code}`) : problem.code,
            }
          : { tone: "text-success", text: t("decoySite.live") };

  return (
    <div className="flex flex-col gap-3.5">
      <Section title={t("nodes.decoy")} desc={t("decoySite.hint")} flush>
        {view.cascade && (
          <SettingRow
            hint={
              <span className="text-warning">
                {t("decoySite.cascade", { name: decoyLabel(view.cascade) })}
              </span>
            }
          />
        )}
        <SettingRow label={t("decoySite.mode")}>
          <SegmentedControl
            fullWidth
            value={site.mode}
            onChange={(v) => patch({ mode: v as DecoyMode })}
            data={[
              { value: "", label: t("decoySite.template") },
              { value: "archive", label: "ZIP" },
              { value: "dir", label: t("decoySite.dir") },
              { value: "proxy", label: t("decoySite.proxy") },
            ]}
          />
        </SettingRow>

        {site.mode === "archive" && (
          <SettingRow
            label={
              site.archive ? (
                <span className="break-all">
                  {site.archive_name || "site.zip"} · {fmtBytes(site.archive_size ?? 0)}
                </span>
              ) : (
                t("decoySite.noArchive")
              )
            }
            hint={t("decoySite.archiveHint", { max: view.max_archive_mb })}
            control={
              <>
                <Button
                  size="xs"
                  variant="light"
                  color="gray"
                  loading={isBusy("upload")}
                  onClick={() => fileRef.current?.click()}
                >
                  {t("decoySite.upload")}
                </Button>
                <input
                  ref={fileRef}
                  type="file"
                  accept=".zip,application/zip"
                  className="hidden"
                  onChange={upload}
                />
              </>
            }
          />
        )}
        {site.mode === "dir" && (
          <SettingRow
            label={t("decoySite.dirPath")}
            hint={t("decoySite.dirHint")}
            wideField
            field={
              <TextInput
                mono
                ariaLabel={t("decoySite.dirPath")}
                value={site.dir ?? ""}
                onChange={(v) => patch({ dir: v })}
                placeholder="/var/www/site"
              />
            }
          />
        )}
        {site.mode === "proxy" && (
          <SettingRow
            label={t("decoySite.proxyURL")}
            hint={t("decoySite.proxyHint")}
            wideField
            field={
              <TextInput
                mono
                ariaLabel={t("decoySite.proxyURL")}
                value={site.proxy ?? ""}
                onChange={(v) => patch({ proxy: v })}
                placeholder="http://127.0.0.1:8081"
              />
            }
          />
        )}
        {/* Only the panel's own server watches for path scanners. */}
        {site.mode === "proxy" && serverId === 0 && (
          <SettingRow hint={<span className="text-warning">{t("decoySite.proxyNoProbe")}</span>} />
        )}
        {site.mode !== "proxy" && (
          <SettingRow
            label={site.mode === "" ? t("decoySite.template") : t("decoySite.fallback")}
            hint={site.mode === "" ? undefined : t("decoySite.fallbackHint")}
            field={
              <Select
                value={template}
                onChange={(v) => form.setDraft({ template: v, site })}
                data={view.templates.map((d) => ({ value: d, label: decoyLabel(d) }))}
              />
            }
          />
        )}
        {status && (
          <SettingRow
            label={t("decoySite.status")}
            hint={
              <>
                <span className={status.tone}>{status.text}</span>
                {problem?.detail && !view.state && (
                  <span dir="ltr" className="mt-0.5 block break-all font-mono">
                    {problem.detail}
                  </span>
                )}
              </>
            }
          />
        )}
      </Section>
      <TabSaveBar
        onSave={save}
        onReset={form.reset}
        dirty={form.isDirty}
        busy={isBusy("save")}
        invalid={incomplete || isBusy("upload")}
      />
    </div>
  );
}
