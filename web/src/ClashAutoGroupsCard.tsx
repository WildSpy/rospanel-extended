import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { type ClashAutoGroup, getSubServerChoices } from "./api";
import { Button, Checkbox, IconButton, IconPlus, IconTrash, Panel, Select, TextInput } from "./ui";

type ServerList = { id: number; name: string }[];

export function validClashAutoGroups(groups: ClashAutoGroup[]) {
  const names = groups.map((group) => group.name.trim());
  return (
    new Set(names).size === names.length &&
    groups.every(
      (group) =>
        group.name.trim() &&
        !/[\r\n]/.test(group.name.trim()) &&
        (group.all || group.server_ids?.length || group.external_ids?.length),
    )
  );
}

function choices(servers: ServerList, selected: number[]) {
  return [
    ...servers,
    ...selected
      .filter((id) => !servers.some((server) => server.id === id))
      .map((id) => ({ id, name: `#${id}` })),
  ];
}

export function ClashAutoGroupsCard({
  value,
  onChange,
}: {
  value: ClashAutoGroup[];
  onChange: (groups: ClashAutoGroup[]) => void;
}) {
  const { t } = useTranslation();
  const [nodes, setNodes] = useState<ServerList>([]);
  const [external, setExternal] = useState<ServerList>([]);
  useEffect(() => {
    getSubServerChoices()
      .then(({ servers, external }) => {
        setNodes(servers);
        setExternal(external);
      })
      .catch(() => {});
  }, []);

  const patch = (index: number, update: Partial<ClashAutoGroup>) =>
    onChange(value.map((group, i) => (index === i ? { ...group, ...update } : group)));

  const add = () => {
    const base = t("subs.clashAutoName");
    let name = base;
    for (let n = 2; value.some((group) => group.name.trim() === name); n++) name = `${base} ${n}`;
    onChange([...value, { name, all: true, server_ids: [], external_ids: [] }]);
  };

  return (
    <Panel
      title={t("subs.clashAutoGroups")}
      aside={
        <Button onClick={add}>
          <IconPlus /> {t("common.add")}
        </Button>
      }
      pad
      bodyClassName="space-y-3"
    >
      <p className="text-sm text-muted">{t("subs.clashAutoHint")}</p>
      {value.map((group, index) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: group names are editable, and rows are never reordered.
        <div key={index} className="space-y-2 rounded-xl border border-brand-600/10 p-3">
          <div className="flex items-center gap-2">
            <div className="min-w-0 flex-1">
              <TextInput
                ariaLabel={t("subs.clashAutoGroupName")}
                placeholder={t("subs.clashAutoGroupName")}
                value={group.name}
                onChange={(name) => patch(index, { name })}
              />
            </div>
            <IconButton
              color="red"
              title={t("common.delete")}
              onClick={() => onChange(value.filter((_, i) => i !== index))}
            >
              <IconTrash />
            </IconButton>
          </div>
          <Select
            label={t("subs.autoMode")}
            value={group.mode ?? ""}
            data={[
              { value: "", label: t("subs.autoRegular") },
              { value: "tor", label: t("subs.autoTor") },
              { value: "all", label: t("subs.autoBoth") },
            ]}
            onChange={(mode) => patch(index, { mode: mode as ClashAutoGroup["mode"] })}
          />
          <Checkbox
            checked={group.all}
            label={t("subs.clashAutoAll")}
            onChange={(all) => patch(index, { all })}
          />
          {!group.all &&
            ([
              ["server_ids", nodes, "subs.clashAutoNodes"],
              ["external_ids", external, "subs.clashAutoExternal"],
            ] as const).map(([field, servers, label]) => {
              const selected = group[field] ?? [];
              const options = choices(servers, selected);
              if (!options.length) return null;
              return (
                <fieldset key={field} className="grid gap-2 sm:grid-cols-2">
                  <legend className="mb-1 text-sm text-muted">{t(label)}</legend>
                  {options.map(({ id, name }) => (
                    <Checkbox
                      key={id}
                      checked={selected.includes(id)}
                      label={name || `#${id}`}
                      onChange={(checked) =>
                        patch(index, { [field]: checked ? [...selected, id] : selected.filter((item) => item !== id) })
                      }
                    />
                  ))}
                </fieldset>
              );
            })}
        </div>
      ))}
      {!validClashAutoGroups(value) && (
        <p role="status" className="text-sm text-red-600">{t("subs.clashAutoInvalid")}</p>
      )}
    </Panel>
  );
}
