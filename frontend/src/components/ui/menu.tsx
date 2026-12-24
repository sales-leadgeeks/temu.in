import { DropdownMenu } from 'radix-ui';
import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';

export function Menu({ trigger, children, label }: { trigger: ReactNode; children: ReactNode; label: string }) {
  return (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger asChild>{trigger}</DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          align="end"
          sideOffset={8}
          aria-label={label}
          className="z-50 min-w-56 rounded-xl border bg-surface p-1.5 text-ink shadow-xl data-[state=open]:animate-in data-[state=open]:fade-in data-[state=open]:zoom-in-95"
        >
          {children}
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  );
}

const item = 'flex min-h-10 w-full items-center gap-2.5 rounded-lg px-2.5 text-[0.95rem] outline-none data-highlighted:bg-brand-soft data-highlighted:text-ink [&_svg]:size-4.5 [&_svg]:text-ink-soft';

export function MenuItem({ children, onSelect, asChild, danger }: { children: ReactNode; onSelect?: () => void; asChild?: boolean; danger?: boolean }) {
  return (
    <DropdownMenu.Item asChild={asChild} onSelect={onSelect} className={cn(item, danger && 'text-holiday [&_svg]:text-holiday')}>
      {children}
    </DropdownMenu.Item>
  );
}

export function MenuLabel({ children }: { children: ReactNode }) {
  return <DropdownMenu.Label className="px-2.5 pt-2 pb-1 text-sm text-ink-soft">{children}</DropdownMenu.Label>;
}

export function MenuLine() {
  return <DropdownMenu.Separator className="my-1.5 h-px bg-line" />;
}

export function MenuChoice({ value, onChange, options }: { value: string; onChange: (value: string) => void; options: { value: string; label: string }[] }) {
  return (
    <DropdownMenu.RadioGroup value={value} onValueChange={onChange}>
      {options.map((o) => (
        <DropdownMenu.RadioItem key={o.value} value={o.value} className={cn(item, 'pl-8 relative')}>
          <DropdownMenu.ItemIndicator className="absolute left-3 size-2 rounded-full bg-brand" />
          {o.label}
        </DropdownMenu.RadioItem>
      ))}
    </DropdownMenu.RadioGroup>
  );
}
