import { beforeEach, describe, expect, it, vi } from 'vitest';

const { createRoot, renderRoot } = vi.hoisted(() => {
    const renderRoot = vi.fn();
    return {
        createRoot: vi.fn(() => ({ render: renderRoot })),
        renderRoot,
    };
});

vi.mock('react-dom/client', () => ({
    default: { createRoot },
}));
vi.mock('../src/App.tsx', () => ({ default: () => null }));
vi.mock('../src/Theme.tsx', () => ({ Theme: ({ children }: { children: unknown }) => children }));

describe('main entry point', () => {
    beforeEach(() => {
        document.body.innerHTML = '<div id="root"></div>';
    });

    it('mounts the application into the root element', async () => {
        await import('../src/main.tsx');

        expect(createRoot).toHaveBeenCalledWith(document.getElementById('root'));
        expect(renderRoot).toHaveBeenCalledOnce();
    });
});
