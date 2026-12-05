import type { DispatcherApi } from '../types';
import { HttpApi } from './http';
import { MockApi } from './mock';

export const mode = import.meta.env.VITE_API_MODE === 'mock' ? 'mock' : 'http';
export const api: DispatcherApi = mode === 'mock' ? new MockApi() : new HttpApi();
