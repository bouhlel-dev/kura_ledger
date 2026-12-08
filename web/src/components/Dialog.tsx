// Dialog plumbing.
//
// ModalDialog owns the imperative open/close of <md-dialog> (its `open`
// attribute does not animate, so we call show()/close()) and forwards the
// cancel/closed events. Screens put a <form> inside and submit it themselves,
// so the dialog never closes before an async call has finished.

import { useEffect, useRef, type ReactNode } from 'react';

import type { MdDialogElement } from './elements';

export function ModalDialog({
  open,
  headline,
  children,
  actions,
  onCancel,
  onClosed,
  type = 'dialog',
  className,
}: {
  open: boolean;
  headline: ReactNode;
  children: ReactNode;
  actions: ReactNode;
  onCancel?: () => void;
  onClosed?: (returnValue: string) => void;
  type?: 'alert' | 'dialog';
  className?: string;
}) {
  const ref = useRef<MdDialogElement>(null);
  const cancelRef = useRef(onCancel);
  const closedRef = useRef(onClosed);
  cancelRef.current = onCancel;
  closedRef.current = onClosed;

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (open) {
      if (!el.open) void el.show();
    } else if (el.open) {
      void el.close();
    }
  }, [open]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const handleClosed = () => closedRef.current?.(el.returnValue ?? '');
    const handleCancel = () => cancelRef.current?.();
    el.addEventListener('closed', handleClosed);
    el.addEventListener('cancel', handleCancel);
    return () => {
      el.removeEventListener('closed', handleClosed);
      el.removeEventListener('cancel', handleCancel);
    };
  }, []);

  return (
    <md-dialog ref={ref} type={type} className={className}>
      <div slot="headline" className="kura-dialog__headline md-typescale-headline-small">
        {headline}
      </div>
      <div slot="content" className="kura-dialog__content">
        {children}
      </div>
      <div slot="actions" className="kura-dialog__actions">
        {actions}
      </div>
    </md-dialog>
  );
}
