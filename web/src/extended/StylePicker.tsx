import { useTranslation } from "react-i18next";
import { DropdownDivider, DropdownItem, DropdownLabel, IconCheck, SegmentedControl } from "../ui";
import { setExtended, useExtended } from "./style";

export function StylePicker({ mobile = false }: { mobile?: boolean }) {
  const { t } = useTranslation();
  const extended = useExtended();
  const label = t("common.interfaceStyle");
  const options = [
    { value: "classic", label: t("common.classicStyle") },
    { value: "extended", label: "Extended" },
  ];
  if (mobile) return (
    <div className="flex flex-wrap items-center justify-between gap-2 border-t border-gray-100 px-3.5 py-2 text-[13px]">
      <span>{label}</span>
      <SegmentedControl nav data={options} value={extended ? "extended" : "classic"}
        onChange={v => setExtended(v === "extended")} />
    </div>
  );
  return <>
    <DropdownDivider />
    <DropdownLabel>{label}</DropdownLabel>
    {options.map(o => (
      <DropdownItem key={o.value} onClick={() => setExtended(o.value === "extended")}>
        <span className="flex items-center justify-between gap-2">
          {o.label}
          {extended === (o.value === "extended") && <IconCheck size={14} className="text-accent" />}
        </span>
      </DropdownItem>
    ))}
  </>;
}
