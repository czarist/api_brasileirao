import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject, signal } from '@angular/core';
import { firstValueFrom } from 'rxjs';

export interface PortalConfig {
  api_url: string;
  key_daily_limit: number;
  anon_daily_limit: number;
  max_keys: number;
}

export interface Me {
  login: string;
  avatar_url: string;
  daily_limit: number;
  used_today: number;
  reset_at: string;
  max_keys: number;
  api_url: string;
  created_at: string;
}

export interface ApiKey {
  id: number;
  name: string;
  prefix: string;
  created_at: string;
  last_used_at: string | null;
  revoked_at: string | null;
}

export interface CreatedKey {
  key: ApiKey;
  secret: string;
}

export interface UsageDay {
  day: string;
  count: number;
}

/** Talks to the portal backend on the same origin. The session is an HttpOnly cookie. */
@Injectable({ providedIn: 'root' })
export class PortalApi {
  private readonly http = inject(HttpClient);

  /** The signed-in account, or null when there is no session. */
  readonly me = signal<Me | null>(null);

  config(): Promise<PortalConfig> {
    return firstValueFrom(this.http.get<PortalConfig>('/portal/api/config'));
  }

  /** Loads the session. Resolves to null on 401 instead of throwing. */
  async loadMe(): Promise<Me | null> {
    try {
      const me = await firstValueFrom(this.http.get<Me>('/portal/api/me'));
      this.me.set(me);
      return me;
    } catch (err) {
      if (err instanceof HttpErrorResponse && err.status === 401) {
        this.me.set(null);
        return null;
      }
      throw err;
    }
  }

  async keys(): Promise<ApiKey[]> {
    const res = await firstValueFrom(this.http.get<{ items: ApiKey[] }>('/portal/api/keys'));
    return res.items;
  }

  createKey(name: string): Promise<CreatedKey> {
    return firstValueFrom(this.http.post<CreatedKey>('/portal/api/keys', { name }));
  }

  revokeKey(id: number): Promise<void> {
    return firstValueFrom(this.http.delete<void>(`/portal/api/keys/${id}`));
  }

  async usage(): Promise<UsageDay[]> {
    const res = await firstValueFrom(this.http.get<{ items: UsageDay[] }>('/portal/api/usage'));
    return res.items;
  }

  async logout(): Promise<void> {
    await firstValueFrom(this.http.post<void>('/auth/logout', null));
    this.me.set(null);
  }

  async deleteAccount(): Promise<void> {
    await firstValueFrom(this.http.delete<void>('/portal/api/me'));
    this.me.set(null);
  }
}

/** Returns the server's message for an API error, or a generic one. */
export function errorMessage(err: unknown): string {
  if (err instanceof HttpErrorResponse) {
    const message = (err.error as { message?: string } | null)?.message;
    if (message) {
      return message;
    }
    if (err.status === 0) {
      return 'The portal is unreachable. Check your connection and try again.';
    }
  }
  return 'Something went wrong. Try again.';
}
