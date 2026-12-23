"use client";

import * as React from "react";
import * as SelectPrimitive from "@radix-ui/react-select";
import { Check, ChevronDown, ChevronUp } from "lucide-react";
import { cn } from "@/lib/utils";

const Select = SelectPrimitive.Root;
const SelectValue = SelectPrimitive.Value;

function SelectTrigger({
  className, children, ...props
}: React.ComponentProps<typeof SelectPrimitive.Trigger>) {
  return (
    <SelectPrimitive.Trigger
      data-slot="select-trigger"
      className={cn("cask-select", className)}
      {...props}
    >
      {children}
      <SelectPrimitive.Icon asChild>
        <ChevronDown size={15} aria-hidden />
      </SelectPrimitive.Icon>
    </SelectPrimitive.Trigger>
  );
}

function SelectContent({
  children, container, className, ...props
}: React.ComponentProps<typeof SelectPrimitive.Content> & {
  container?: HTMLElement | null;
}) {
  return (
    <SelectPrimitive.Portal container={container}>
      <SelectPrimitive.Content
        data-slot="select-content"
        className={cn("cask-options", className)}
        position="popper"
        sideOffset={5}
        collisionPadding={10}
        {...props}
      >
        <SelectPrimitive.ScrollUpButton className="option-scroll">
          <ChevronUp size={15} />
        </SelectPrimitive.ScrollUpButton>
        <SelectPrimitive.Viewport className="option-list">
          {children}
        </SelectPrimitive.Viewport>
        <SelectPrimitive.ScrollDownButton className="option-scroll">
          <ChevronDown size={15} />
        </SelectPrimitive.ScrollDownButton>
      </SelectPrimitive.Content>
    </SelectPrimitive.Portal>
  );
}

function SelectGroup({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <SelectPrimitive.Group data-slot="select-group">
      <SelectPrimitive.Label data-slot="select-label">{label}</SelectPrimitive.Label>
      {children}
    </SelectPrimitive.Group>
  );
}

// Empty values such as "All sources" are real choices. Radix reserves
// the empty string for clearing a selection, so prefix every option equally.
const keyOf = (value: string | number) => `v:${value}`;

function SelectItem({
  children, value, className, ...props
}: Omit<React.ComponentProps<typeof SelectPrimitive.Item>, "value"> & {
  value: string | number;
}) {
  return (
    <SelectPrimitive.Item
      data-slot="select-item"
      data-value={value}
      value={keyOf(value)}
      className={cn("cask-option", className)}
      {...props}
    >
      <SelectPrimitive.ItemText>{children}</SelectPrimitive.ItemText>
      <SelectPrimitive.ItemIndicator className="option-check">
        <Check size={15} strokeWidth={2.2} />
      </SelectPrimitive.ItemIndicator>
    </SelectPrimitive.Item>
  );
}

type FieldProps = {
  value: string | number;
  onValueChange: (value: string) => void;
  disabled?: boolean;
  required?: boolean;
  name?: string;
  className?: string;
  "aria-label"?: string;
  children: React.ReactNode;
};

function SelectField({
  value, onValueChange, disabled, required, name, className, children,
  "aria-label": label,
}: FieldProps) {
  const trigger = React.useRef<HTMLButtonElement>(null);
  const [container, setContainer] = React.useState<HTMLElement | null>(null);

  return (
    <Select
      value={keyOf(value)}
      onValueChange={(next) => {
        if (next.startsWith("v:")) onValueChange(next.slice(2));
      }}
      onOpenChange={(open) => {
        // Native modal dialogs are in the browser top layer. A menu in
        // document.body would be inert and behind the dialog backdrop.
        if (open) setContainer(trigger.current?.closest("dialog") ?? null);
      }}
      disabled={disabled}
      required={required}
    >
      <SelectTrigger ref={trigger} aria-label={label} className={className} data-value={value}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent container={container}>{children}</SelectContent>
      {name && <input type="hidden" name={name} value={value} disabled={disabled} />}
    </Select>
  );
}

export { Select, SelectTrigger, SelectContent, SelectValue, SelectGroup, SelectItem, SelectField };
