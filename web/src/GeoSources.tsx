import { useState } from "react";
import { useTranslation } from "react-i18next";
import { deleteGeoSource, fetchGeoSource, saveGeoSource, type GeoInfo, type GeoSource } from "./api";
import { useAction } from "./hooks";
import { FileRow } from "./RoutingEditor";
import {
  Button,
  IconButton,
  IconPencil,
  IconPlus,
  IconRestart,
  IconTrash,
  Modal,
  Section,
  Textarea,
  TextInput,
  useConfirm,
} from "./ui";

// GeoSources lists the extra geosite/geoip databases beside the default ones: the ones
// the panel knows, and the operator's own. A server downloads one only once its rules
// read it, so there is nothing to switch on or off here.
export function GeoSources({
  sources,
  urls,
  onInfo,
}: {
  sources: GeoSource[];
  urls?: Record<string, string[]>;
  onInfo: (info: GeoInfo) => void;
}) {
  const { t } = useTranslation();
  const { run, isBusy } = useAction();
  const { confirm, confirmNode } = useConfirm();
  const [form, setForm] = useState<{ name: string; urls: string; isNew: boolean } | null>(null);

  const save = () =>
    run(
      async () => {
        if (!form) return;
        const urls = form.urls.split(/\s+/).filter(Boolean);
        onInfo(await saveGeoSource({ name: form.name.trim(), urls }));
        setForm(null);
      },
      { key: "save" },
    );

  const remove = async (s: GeoSource) => {
    const ok = await confirm({
      title: t("route.geoDeleteTitle", { file: s.name }),
      body: s.builtin ? t("route.geoDeleteFile") : t("route.geoDeleteSource"),
      confirmLabel: t("common.delete"),
      danger: true,
    });
    if (ok) await run(async () => onInfo(await deleteGeoSource(s.name)), { key: s.name });
  };

  const note = (s: GeoSource) => {
    const parts: string[] = [];
    if (s.kind)
      parts.push(
        t(s.kind === "ip" ? "route.geoKindIP" : "route.geoKindDomain", { n: s.categories }),
      );
    if (s.used_by.length > 0)
      parts.push(
        t("route.geoUsedBy", { where: s.used_by.map((w) => w || t("route.geoThisServer")).join(", ") }),
      );
    else parts.push(t("route.geoUnused"));
    return parts.join(" · ");
  };

  return (
    <Section
      title={t("route.geoSources")}
      desc={t("route.geoSourcesHint")}
      action={
        <Button
          variant="light"
          size="xs"
          onClick={() => setForm({ name: "", urls: "", isNew: true })}
        >
          <IconPlus size={14} />
          {t("common.add")}
        </Button>
      }
      flush
    >
      {sources.map((s) => (
        <FileRow
          key={s.name}
          file={s.file}
          urls={urls?.[s.name]}
          note={note(s)}
          control={
            <div className="flex gap-1">
              <IconButton
                compact
                title={s.file.present ? t("common.refresh") : t("route.geoDownload")}
                disabled={s.file.loading || isBusy(s.name)}
                onClick={() =>
                  run(async () => onInfo(await fetchGeoSource(s.name)), { key: s.name })
                }
              >
                <IconRestart size={14} />
              </IconButton>
              {!s.builtin && (
                <IconButton
                  compact
                  title={t("common.edit")}
                  onClick={() => setForm({ name: s.name, urls: s.urls.join("\n"), isNew: false })}
                >
                  <IconPencil size={14} />
                </IconButton>
              )}
              {(!s.builtin || s.file.present) && (
                <IconButton
                  compact
                  color="red"
                  title={t("common.delete")}
                  disabled={s.file.loading || isBusy(s.name)}
                  onClick={() => remove(s)}
                >
                  <IconTrash size={14} />
                </IconButton>
              )}
            </div>
          }
        />
      ))}
      <Modal
        open={!!form}
        onClose={() => setForm(null)}
        title={form?.isNew ? t("route.geoAddTitle") : form?.name}
      >
        {form && (
          <div className="flex flex-col gap-3">
            {form.isNew && (
              <>
                <TextInput
                  label={t("route.geoFileName")}
                  value={form.name}
                  onChange={(name) => setForm({ ...form, name })}
                  placeholder="geosite_MY.dat"
                  mono
                  autoFocus
                />
                <p className="-mt-2 text-[11px] text-ink-muted">
                  {t("route.geoFileNameHint", {
                    rule: `ext:${form.name.trim() || "geosite_MY.dat"}:…`,
                  })}
                </p>
              </>
            )}
            <Textarea
              label={t("route.geoURLs")}
              value={form.urls}
              onChange={(urls) => setForm({ ...form, urls })}
              placeholder="https://github.com/…/releases/latest/download/geosite.dat"
              hint={t("route.geoURLsHint")}
              rows={3}
              mono
            />
            <div className="flex justify-end gap-2">
              <Button variant="light" color="gray" onClick={() => setForm(null)}>
                {t("common.cancel")}
              </Button>
              <Button
                onClick={save}
                loading={isBusy("save")}
                disabled={!form.name.trim() || !form.urls.trim()}
              >
                {t("route.geoSaveAndDownload")}
              </Button>
            </div>
          </div>
        )}
      </Modal>
      {confirmNode}
    </Section>
  );
}
