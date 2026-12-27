import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import FilterDialog from '../src/components/FilterDialog';
import { PhotoService } from '../src/services/PhotoService';

describe('FilterDialog', () => {
    beforeEach(() => {
        PhotoService.setFilter(undefined);
    });

    it('toggles date filters, warns about inverted ranges, swaps dates, and applies them', async () => {
        const user = userEvent.setup();
        const onClose = vi.fn();
        render(<FilterDialog open onClose={onClose} />);

        const beforeToggle = screen.getByLabelText('Not before');
        const afterToggle = screen.getByLabelText('Not after');
        const beforeInput = document.querySelector<HTMLInputElement>('input[type="datetime-local"]')!;

        await user.click(beforeToggle);
        await user.click(afterToggle);
        expect(beforeInput).toBeEnabled();
        fireEvent.change(beforeInput, { target: { value: '2024-06-08T10:30' } });
        const afterInput = document.querySelectorAll<HTMLInputElement>('input[type="datetime-local"]')[1];
        fireEvent.change(afterInput, { target: { value: '2024-06-07T09:15' } });
        expect(screen.getByRole('alert')).toHaveTextContent('"Not before" refers to a date/time');

        await user.click(screen.getByRole('button', { name: /Swap "Not before"/ }));
        expect(screen.queryByRole('alert')).not.toBeInTheDocument();

        await user.click(screen.getByLabelText('On this day'));
        const dateInput = document.querySelector<HTMLInputElement>('input[type="date"]')!;
        fireEvent.change(dateInput, { target: { value: '2020-12-31' } });
        await user.click(screen.getByRole('button', { name: 'Apply' }));

        const filter = PhotoService.getFilter();
        expect(filter?.notBefore?.toISOString()).toBe('2024-06-07T09:15:00.000Z');
        expect(filter?.notAfter?.toISOString()).toBe('2024-06-08T10:30:00.000Z');
        expect(filter?.onThisDay?.toISOString()).toBe('2020-12-31T00:00:00.000Z');
        expect(onClose).toHaveBeenCalledOnce();
    });

    it('applies the selected search and similarity scores', async () => {
        const user = userEvent.setup();
        PhotoService.setFilter({ minScoreSearch: 0.2, minScoreSimilar: 0 });
        render(<FilterDialog open />);

        await user.click(screen.getByRole('tab', { name: 'Similarity' }));
        const sliders = screen.getAllByRole('slider');
        fireEvent.change(sliders[0], { target: { value: '70' } });
        fireEvent.change(sliders[1], { target: { value: '35' } });
        await user.click(screen.getByRole('button', { name: 'Apply' }));

        expect(PhotoService.getFilter()?.minScoreSearch).toBe(0.7);
        expect(PhotoService.getFilter()?.minScoreSimilar).toBe(0.35);
    });

    it('caps scores above one and clears scores at or below zero', async () => {
        const user = userEvent.setup();
        PhotoService.setFilter({ minScoreSearch: 1.5, minScoreSimilar: 0 });
        render(<FilterDialog open />);

        await user.click(screen.getByRole('button', { name: 'Apply' }));
        expect(PhotoService.getFilter()?.minScoreSearch).toBe(1);
        expect(PhotoService.getFilter()?.minScoreSimilar).toBeUndefined();
    });

    it('resets draft filter edits and closes without requiring an onClose callback', async () => {
        const user = userEvent.setup();
        const notBefore = new Date('2024-01-01T00:00:00Z');
        PhotoService.setFilter({ notBefore });
        render(<FilterDialog open />);

        const beforeInput = document.querySelector<HTMLInputElement>('input[type="datetime-local"]')!;
        fireEvent.change(beforeInput, { target: { value: '2024-02-02T00:00' } });
        await user.click(screen.getByRole('button', { name: 'Reset' }));
        expect(beforeInput).toHaveValue('2024-01-01T00:00');

        await user.click(screen.getByRole('button', { name: 'Close' }));
        expect(PhotoService.getFilter()?.notBefore).toEqual(notBefore);
    });

    it('leaves disabled date inputs unchanged when toggles are off', async () => {
        const user = userEvent.setup();
        render(<FilterDialog open />);

        const beforeInput = document.querySelector<HTMLInputElement>('input[type="datetime-local"]')!;
        expect(beforeInput).toBeDisabled();
        await user.click(screen.getByRole('button', { name: 'Apply' }));
        expect(PhotoService.getFilter()).toMatchObject({
            minScoreSearch: undefined,
            minScoreSimilar: undefined,
        });
    });
});
