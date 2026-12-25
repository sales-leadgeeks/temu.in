import { DropdownMenu } from 'radix-ui';
import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Mark } from './mark';

export function Menu({ trigger, children, label }: { trigger: ReactNode; children: ReactNode; label: string }) {
  return (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger asChild>{trigger}</DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          align="end"
          sideOffset={6}
          collisionPadding={12}
          aria-label={label}
          className="z-50 max-h-(--radix-dropdown-menu-content-available-height) min-w-64 origin-top overflow-y-auto border-[1.5px] border-print bg-raised text-ink motion-safe:transition-[scale,opacity] motion-safe:duration-(--t-state) motion-safe:ease-arrive motion-safe:starting:scale-y-95 motion-safe:starting:opacity-0"
        >
          {children}
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  );
}

const item = 'flex min-h-11 w-full items-center gap-2.5 px-4 outline-none data-highlighted:bg-tint';

export function MenuItem({ children, onSelect, asChild, danger }: { children: ReactNode; onSelect?: () => void; asChild?: boolean; danger?: boolean }) {
  return (
    <DropdownMenu.Item asChild={asChild} onSelect={onSelect} className={cn(item, danger && 'text-num')}>
      {children}
    </DropdownMenu.Item>
  );
}

export function MenuLabel({ children }: { children: ReactNode }) {
  return <DropdownMenu.Label className="type-label px-4 pt-3 pb-1">{children}</DropdownMenu.Label>;
}

export function MenuLine() {
  return <DropdownMenu.Separator className="my-1.5 h-px bg-rule" />;
}

export function MenuChoice({ value, onChange, options }: { value: string; onChange: (value: string) => void; options: { value: string; label: string }[] }) {
  return (
    <DropdownMenu.RadioGroup value={value} onValueChange={onChange}>
      {options.map((o) => (
        <DropdownMenu.RadioItem key={o.value} value={o.value} className={item}>
          <Mark kind={o.value === value ? 'tick' : 'empty'} className={o.value === value ? 'text-pen' : 'text-rule-strong'} />
          {o.label}
        </DropdownMenu.RadioItem>
      ))}
    </DropdownMenu.RadioGroup>
  );
}
