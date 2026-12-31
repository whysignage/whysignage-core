import React, { useEffect, useRef } from 'react';

export interface ModalDialogProps {
  open?: boolean;
  ariaLabel?: string;
  ariaLabelledBy?: string;
  onClose?: () => void;
  closeOnBackdrop?: boolean;
  className?: string;
  children: React.ReactNode;
}

const DEFAULT_DIALOG_CLASS =
  'fixed inset-0 z-50 m-0 h-full w-full max-h-none max-w-none border-0 bg-transparent p-4 text-inherit ws-backdrop open:flex items-center justify-center';

export const ModalDialog: React.FC<ModalDialogProps> = ({
  open = true,
  ariaLabel,
  ariaLabelledBy,
  onClose,
  closeOnBackdrop = false,
  className,
  children,
}) => {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  useEffect(() => {
    const el = dialogRef.current;
    if (!open || !el) return;

    let unmounting = false;

    if (!el.open) {
      if (typeof el.showModal === 'function') {
        try {
          el.showModal();
        } catch {
          el.setAttribute('open', '');
        }
      } else {
        el.setAttribute('open', '');
      }
    }

    const handleCancel = (ev: Event) => {
      if (!onCloseRef.current) {
        ev.preventDefault();
      }
    };

    const handleClose = () => {
      // A deferred close event from a previous mount can arrive after showModal() reopens it.
      if (!unmounting && !el.open) {
        onCloseRef.current?.();
      }
    };

    el.addEventListener('cancel', handleCancel);
    el.addEventListener('close', handleClose);

    const needsLightDismissFallback =
      closeOnBackdrop &&
      typeof HTMLDialogElement !== 'undefined' &&
      !('closedBy' in HTMLDialogElement.prototype);

    let pressedBackdrop = false;
    const handlePointerDown = (ev: PointerEvent) => {
      pressedBackdrop = ev.target === el;
    };
    const handlePointerUp = (ev: PointerEvent) => {
      if (pressedBackdrop && ev.target === el && onCloseRef.current) {
        if (typeof el.close === 'function') {
          el.close();
        } else {
          el.removeAttribute('open');
          onCloseRef.current();
        }
      }
      pressedBackdrop = false;
    };

    if (needsLightDismissFallback) {
      el.addEventListener('pointerdown', handlePointerDown);
      el.addEventListener('pointerup', handlePointerUp);
    }

    return () => {
      unmounting = true;
      el.removeEventListener('cancel', handleCancel);
      el.removeEventListener('close', handleClose);
      if (needsLightDismissFallback) {
        el.removeEventListener('pointerdown', handlePointerDown);
        el.removeEventListener('pointerup', handlePointerUp);
      }
      if (el.open) {
        if (typeof el.close === 'function') {
          try {
            el.close();
          } catch {
            el.removeAttribute('open');
          }
        } else {
          el.removeAttribute('open');
        }
      }
    };
  }, [open, closeOnBackdrop]);

  if (!open) return null;

  const closedByValue = !onClose ? 'none' : closeOnBackdrop ? 'any' : 'closerequest';

  return (
    <dialog
      ref={dialogRef}
      aria-label={ariaLabel}
      aria-labelledby={ariaLabelledBy}
      className={className ? `${DEFAULT_DIALOG_CLASS} ${className}` : DEFAULT_DIALOG_CLASS}
      {...({ closedby: closedByValue } as React.DialogHTMLAttributes<HTMLDialogElement>)}
    >
      {children}
    </dialog>
  );
};
