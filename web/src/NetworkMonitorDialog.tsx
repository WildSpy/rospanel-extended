import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { getNetworkMonitor, saveNetworkMonitor, type NetworkMonitor } from "./api";
import { errMessage, notifyError, notifySuccess } from "./notify";
import { Button, CenterLoader, Modal, Select, Switch } from "./ui";

export function NetworkMonitorDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const [config, setConfig] = useState<NetworkMonitor>();
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    getNetworkMonitor().then(setConfig).catch(e => notifyError(errMessage(e)));
  }, []);
  const modes = ["auto", "icmp", "tcp", "off"] as const;
  const ping = config?.mode === "auto" || config?.mode === "icmp";
  async function save() {
    if (!config) return;
    setSaving(true);
    try {
      await saveNetworkMonitor(config);
      notifySuccess(t("common.saved"));
      onClose();
    } catch (e) {
      notifyError(errMessage(e));
    } finally {
      setSaving(false);
    }
  }
  return (
    <Modal open onClose={onClose} title={t("networkMonitor.title")}
      footer={<Button disabled={!config} loading={saving} onClick={save}>{t("common.save")}</Button>}>
      {!config ? <CenterLoader /> : (
        <div className="grid gap-4 text-sm">
          <div className="grid gap-1">
            {t("networkMonitor.method")}
            <Select value={config.mode} data={modes.map(value => ({ value, label: t(`networkMonitor.${value}`) }))}
              onChange={value => {
                const mode = modes.find(m => m === value);
                if (mode) setConfig({ ...config, mode, ...(mode === "tcp" || mode === "off" ? { auto_ping: false, peers: false } : {}) });
              }} />
          </div>
          {config.mode !== "off" && (
            <div className="grid gap-1">
              {t("networkMonitor.interval")}
              <Select value={String(config.interval)} onChange={value => setConfig({ ...config, interval: Number(value) })}
                data={[60, 120, 300, 600].map(n => ({ value: String(n), label: String(n) }))} />
            </div>
          )}
          {ping && <>
            <div className="flex items-center justify-between gap-3">
              {t("networkMonitor.peers")}
              <Switch label={t("networkMonitor.peers")} checked={config.peers} onChange={peers => setConfig({ ...config, peers })} />
            </div>
            <div className="grid gap-1">
              <div className="flex items-center justify-between gap-3">
                {t("networkMonitor.setup")}
                <Switch label={t("networkMonitor.setup")} checked={config.auto_ping} onChange={auto_ping => setConfig({ ...config, auto_ping })} />
              </div>
              <p className="text-xs text-ink-muted">{t("networkMonitor.warning")}</p>
            </div>
          </>}
          <p className="text-xs text-ink-muted">{t("networkMonitor.note")}</p>
        </div>
      )}
    </Modal>
  );
}
