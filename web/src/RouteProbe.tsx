import { useState } from "react";
import { useTranslation } from "react-i18next";
import { probeRoute, type RouteProbeResult } from "./api";
import { useAction } from "./hooks";
import { Button, Mono, Section, TextInput } from "./ui";

// RouteProbe asks the server's saved rules where they send a host. Xray itself answers,
// so the geo databases, regexps and the order of the rules all count.
export function RouteProbe({ serverId, dirty }: { serverId: number; dirty: boolean }) {
  const { t } = useTranslation();
  const { run, busy } = useAction();
  const [host, setHost] = useState("");
  const [res, setRes] = useState<RouteProbeResult | null>(null);

  const check = () =>
    run(async () => {
      setRes(null);
      setRes(await probeRoute(serverId, host));
    });

  const way = (r: RouteProbeResult) =>
    r.via === "direct"
      ? t("route.direct")
      : r.via === "block"
        ? t("route.probeBlocked")
        : r.via === "warp"
          ? "WARP"
          : r.via === "opera"
            ? "Opera VPN"
            : r.via === "tor"
              ? "Tor"
              : (r.name ?? r.via);

  return (
    <Section title={t("route.probeTitle")} desc={t("route.probeHint")}>
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (host.trim() && !busy) check();
        }}
      >
        <div className="min-w-0 flex-1">
          <TextInput
            value={host}
            onChange={setHost}
            placeholder="example.com"
            ariaLabel={t("route.probeTitle")}
            mono
            nav
          />
        </div>
        <Button type="submit" variant="light" loading={busy} disabled={!host.trim()} nav>
          {t("route.probeCheck")}
        </Button>
      </form>
      {dirty && <p className="text-[11px] text-warning">{t("route.probeUnsaved")}</p>}
      {res && (
        <div className="flex flex-col gap-1 text-xs" aria-live="polite">
          <p>
            <Mono className="break-all">{res.host}</Mono>
            {" → "}
            <b className={res.via === "block" ? "text-danger" : "text-ink"}>{way(res)}</b>
          </p>
          <p className="break-words text-ink-muted">
            {res.entry
              ? t(res.by_ip ? "route.probeByIP" : "route.probeByDomain", { rule: res.entry })
              : t("route.probeNoRule")}
          </p>
          {res.ips.length > 0 && res.ips[0] !== res.host && (
            <p className="break-words text-[11px] text-ink-muted">IP: {res.ips.join(", ")}</p>
          )}
          {res.skipped.length > 0 && (
            <p className="text-[11px] text-warning">
              {t("route.probeSkipped", { files: res.skipped.join(", ") })}
            </p>
          )}
        </div>
      )}
    </Section>
  );
}
