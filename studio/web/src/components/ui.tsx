import React, { useEffect, useId, useRef } from 'react';
import { motion } from 'motion/react';
import { X } from 'lucide-react';

export function cn(...classes: (string | false | null | undefined)[]): string {
  return classes.filter(Boolean).join(' ');
}

export type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'destructive';
export type ButtonSize = 'sm' | 'md' | 'lg';

export interface ButtonProps extends Omit<React.ButtonHTMLAttributes<HTMLButtonElement>, 'disabled'> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  label?: string;
  icon?: React.ReactNode;
  isLoading?: boolean;
  isDisabled?: boolean;
  disabled?: boolean;
}

const BUTTON_VARIANTS: Record<ButtonVariant, string> = {
  primary: 'bg-accent text-accent-fg border border-transparent hover:opacity-90',
  secondary: 'bg-surface-2 text-ink border border-border-strong hover:bg-surface-3',
  ghost: 'bg-transparent text-ink border border-transparent hover:bg-surface-2',
  danger: 'bg-err-bg text-err border border-err/50 hover:opacity-90',
  destructive: 'bg-err text-white border border-transparent hover:opacity-90',
};

const BUTTON_SIZES: Record<ButtonSize, string> = {
  sm: 'h-7 px-2.5 text-xs gap-1.5 rounded-md',
  md: 'h-8.5 px-3 text-[13px] gap-1.5 rounded-lg',
  lg: 'h-10 px-4 text-sm gap-2 rounded-lg',
};

export const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  {
    variant = 'secondary',
    size = 'md',
    label,
    icon,
    isLoading,
    isDisabled,
    disabled,
    className,
    type = 'button',
    children,
    ...rest
  },
  ref,
) {
  const inactive = Boolean(disabled || isDisabled || isLoading);
  return (
    <button
      ref={ref}
      type={type}
      disabled={inactive}
      className={cn(
        'inline-flex shrink-0 cursor-pointer items-center justify-center whitespace-nowrap font-semibold transition-opacity select-none disabled:cursor-not-allowed disabled:opacity-50',
        BUTTON_VARIANTS[variant],
        BUTTON_SIZES[size],
        className,
      )}
      {...rest}
    >
      {isLoading ? (
        <progress aria-label={label || 'Loading'} className="loading-spinner" />
      ) : (
        icon && (
          <span aria-hidden="true" className="inline-flex shrink-0">
            {icon}
          </span>
        )
      )}
      {label ?? children}
    </button>
  );
});

export type BadgeVariant = 'neutral' | 'info' | 'success' | 'warning' | 'error' | 'danger';

const BADGE_VARIANTS: Record<BadgeVariant, string> = {
  neutral: 'bg-surface-2 text-ink-muted border-border',
  info: 'bg-info-bg text-info border-info/35',
  success: 'bg-ok-bg text-ok border-ok/35',
  warning: 'bg-warn-bg text-warn border-warn/35',
  error: 'bg-err-bg text-err border-err/35',
  danger: 'bg-err-bg text-err border-err/35',
};

export function Badge({
  variant = 'neutral',
  label,
  icon,
  children,
  className,
  title,
}: {
  variant?: BadgeVariant;
  label?: string;
  icon?: React.ReactNode;
  children?: React.ReactNode;
  className?: string;
  title?: string;
}) {
  return (
    <span
      title={title}
      className={cn(
        'inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-semibold leading-4 whitespace-nowrap',
        BADGE_VARIANTS[variant],
        className,
      )}
    >
      {icon && (
        <span aria-hidden="true" className="inline-flex shrink-0">
          {icon}
        </span>
      )}
      {label ?? children}
    </span>
  );
}

export function Card({
  children,
  className,
}: {
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <section
      className={cn('rounded-xl border border-border bg-surface text-ink min-w-0', className)}
    >
      {children}
    </section>
  );
}

export function SegmentedControl<T extends string>({
  options,
  value,
  onChange,
  ariaLabel,
  className,
  layoutId,
}: {
  options: { id: T; label: string; badge?: string | number; icon?: React.ReactNode }[];
  value: T;
  onChange: (next: T) => void;
  ariaLabel: string;
  className?: string;
  layoutId?: string;
}) {
  const autoId = useId();
  const groupId = layoutId || `seg-${autoId}`;
  return (
    <div
      role="group"
      aria-label={ariaLabel}
      className={cn(
        'inline-flex flex-wrap items-center gap-0.5 rounded-lg border border-border bg-surface-2 p-0.5',
        className,
      )}
    >
      {options.map((opt) => {
        const active = value === opt.id;
        return (
          <button
            key={opt.id}
            type="button"
            aria-pressed={active}
            onClick={() => onChange(opt.id)}
            className={cn(
              'relative inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-semibold transition-colors whitespace-nowrap',
              active ? 'text-accent-fg' : 'text-ink-muted hover:text-ink',
            )}
          >
            {active && (
              <motion.span
                layoutId={groupId}
                transition={{ type: 'spring', stiffness: 520, damping: 38 }}
                className="absolute inset-0 rounded-md bg-accent"
              />
            )}
            <span className="relative z-10 inline-flex items-center gap-1.5">
              {opt.icon && <span aria-hidden="true">{opt.icon}</span>}
              <span>{opt.label}</span>
              {opt.badge !== undefined && opt.badge !== '' && (
                <span
                  className={cn(
                    'rounded-full px-1.5 text-[10px] font-bold',
                    active ? 'bg-accent-fg/20 text-accent-fg' : 'bg-surface-3 text-ink-muted',
                  )}
                >
                  {opt.badge}
                </span>
              )}
            </span>
          </button>
        );
      })}
    </div>
  );
}

export function StatRow({
  items,
}: {
  items: { label: string; value: string | number; hint?: string }[];
}) {
  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      {items.map((item) => (
        <div
          key={item.label}
          className="rounded-xl border border-border bg-surface px-4 py-3 flex flex-col gap-0.5"
        >
          <span className="text-[11.5px] font-medium text-ink-muted">{item.label}</span>
          <span className="text-2xl font-bold tracking-tight tabular-nums text-ink">
            {item.value}
          </span>
          {item.hint && <span className="text-[11px] text-ink-muted">{item.hint}</span>}
        </div>
      ))}
    </div>
  );
}

/**
 * Accessible native <dialog> light-dismiss fallback for browsers without closedBy.
 */
export function useDialogLightDismiss(
  ref: React.RefObject<HTMLDialogElement | null>,
  enabled: boolean,
) {
  useEffect(() => {
    const dialog = ref.current;
    if (!dialog || !enabled) return;
    if ('closedBy' in HTMLDialogElement.prototype) return;

    const outside = (e: PointerEvent) => {
      const r = dialog.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    let pressedOutside = false;
    const onDown = (e: PointerEvent) => {
      pressedOutside = outside(e);
    };
    const onUp = (e: PointerEvent) => {
      if (pressedOutside && outside(e)) dialog.close();
    };
    dialog.addEventListener('pointerdown', onDown);
    dialog.addEventListener('pointerup', onUp);
    return () => {
      dialog.removeEventListener('pointerdown', onDown);
      dialog.removeEventListener('pointerup', onUp);
    };
  }, [ref, enabled]);
}

export function SideSheet({
  open,
  onClose,
  title,
  subtitle,
  wide = false,
  footer,
  children,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  subtitle?: string;
  wide?: boolean;
  footer?: React.ReactNode;
  children: React.ReactNode;
}) {
  const ref = useRef<HTMLDialogElement | null>(null);
  const titleId = useId();
  useDialogLightDismiss(ref, open);

  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (open && !d.open) {
      d.showModal();
    } else if (!open && d.open) {
      d.close();
    }
  }, [open]);

  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      {...({ closedby: 'any' } as Record<string, string>)}
      onClose={() => {
        if (ref.current) ref.current.returnValue = '';
        onClose();
      }}
      className={cn(
        'side-sheet',
        wide ? 'w-[min(95vw,980px)]' : 'w-[min(94vw,660px)]',
      )}
    >
      <div className="flex items-start justify-between gap-3 border-b border-border px-5 py-3.5 shrink-0 bg-surface">
        <div className="min-w-0">
          <h1 id={titleId} className="m-0 text-base font-bold tracking-tight text-ink truncate">
            {title}
          </h1>
          {subtitle && (
            <p className="m-0 mt-0.5 text-xs text-ink-muted truncate">{subtitle}</p>
          )}
        </div>
        <button
          type="button"
          aria-label="Close panel"
          onClick={() => ref.current?.close()}
          className="inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface-2 text-ink hover:bg-surface-3"
        >
          <X size={15} />
        </button>
      </div>
      <div className="flex-1 overflow-y-auto px-5 py-4 min-h-0">{children}</div>
      {footer && (
        <div className="border-t border-border bg-surface-2 px-5 py-3 shrink-0">{footer}</div>
      )}
    </dialog>
  );
}
