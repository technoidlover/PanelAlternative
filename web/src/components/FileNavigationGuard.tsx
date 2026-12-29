import { createContext, useContext, useRef, type ReactNode } from 'react';

const NavigationContext = createContext({
  register: (_guard: () => boolean): (() => void) => () => {},
  allowNavigation: (): boolean => true,
});

export function FileNavigationProvider({ children }: { children: ReactNode }) {
  const guard = useRef<(() => boolean) | null>(null);
  const value = useRef({
    register: (next: () => boolean) => {
      guard.current = next;
      return () => { if (guard.current === next) guard.current = null; };
    },
    allowNavigation: () => guard.current?.() ?? true,
  });
  return <NavigationContext.Provider value={value.current}>{children}</NavigationContext.Provider>;
}

export const useFileNavigation = () => useContext(NavigationContext);
