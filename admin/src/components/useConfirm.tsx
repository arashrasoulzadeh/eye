"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { ConfirmDialog } from "./ConfirmDialog";

type Confirmation = {
  title: string;
  description?: string;
  confirmLabel?: string;
  danger?: boolean;
};

// A second request while a dialog is open is cancelled rather than replacing
// the action the user is currently reviewing.
export function useConfirm() {
  const [request, setRequest] = useState<Confirmation | null>(null);
  const resolve = useRef<((answer: boolean) => void) | null>(null);

  const confirm = useCallback((options: Confirmation): Promise<boolean> => {
    if (resolve.current) return Promise.resolve(false);
    return new Promise((done) => {
      resolve.current = done;
      setRequest(options);
    });
  }, []);

  const finish = useCallback((answer: boolean) => {
    const done = resolve.current;
    resolve.current = null;
    setRequest(null);
    done?.(answer);
  }, []);

  useEffect(() => () => {
    resolve.current?.(false);
    resolve.current = null;
  }, []);

  const confirmation = request && (
    <ConfirmDialog
      open
      {...request}
      onConfirm={() => finish(true)}
      onCancel={() => finish(false)}
    />
  );
  return { confirm, confirmation };
}
