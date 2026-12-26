"use client";

import {
  Children,
  isValidElement,
  useRef,
  useImperativeHandle,
  useState,
  type ComponentPropsWithRef,
  type ReactNode,
} from "react";
import { Combobox, type ComboOption } from "./Combobox";
import { translate, useLanguage } from "./LanguageContext";

type Props = ComponentPropsWithRef<"select"> & { searchable?: boolean };

function optionText(node: ReactNode): string {
  return Children.toArray(node)
    .map((child) =>
      typeof child === "string" || typeof child === "number"
        ? String(child)
        : isValidElement<{ children?: ReactNode }>(child)
          ? optionText(child.props.children)
          : "",
    )
    .join("");
}

export function SmartSelect({ searchable, children, ...props }: Props) {
  const { language } = useLanguage();
  const native = useRef<HTMLSelectElement>(null);
  useImperativeHandle(props.ref, () => native.current!, []);
  const [local, setLocal] = useState(String(props.defaultValue ?? ""));
  const options: ComboOption[] = [];
  let supported = true;
  Children.forEach(children, (child) => {
    if (child == null || typeof child === "boolean") return;
    if (
      !isValidElement<{ value?: string | number; children?: ReactNode; disabled?: boolean }>(child) ||
      child.type !== "option"
    ) {
      supported = false;
      return;
    }
    const label = optionText(child.props.children);
    options.push({ value: String(child.props.value ?? label), label, disabled: child.props.disabled });
  });
  if (props.multiple || !supported || searchable === false) {
    return <select {...props} ref={native} className={`eye-control ${props.className ?? ""}`}>{children}</select>;
  }
  const value = props.value === undefined ? local || options[0]?.value || "" : String(props.value);
  function select(next: string) {
    if (!native.current) return;
    setLocal(next);
    native.current.value = next;
    native.current.dispatchEvent(new Event("change", { bubbles: true }));
  }
  const nativeProps = { ...props, id: undefined, ref: undefined };
  return (
    <>
      <Combobox
        selectionOnly
        className={props.className}
        value={value}
        onChange={select}
        options={options}
        id={props.id}
        ariaLabel={props["aria-label"]}
        describedBy={props["aria-describedby"]}
        invalid={props["aria-invalid"]}
        required={props.required}
        disabled={props.disabled}
        placeholder={translate("Search options", language)}
        emptyMessage={translate("No results", language)}
      />
      <select
        {...nativeProps}
        ref={native}
        hidden
        aria-hidden="true"
        tabIndex={-1}
      >
        {children}
      </select>
    </>
  );
}
