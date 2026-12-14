import { DatePipe, DecimalPipe } from '@angular/common';
import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { ApiKey, CreatedKey, PortalApi, UsageDay, errorMessage } from '../portal-api';

@Component({
  selector: 'app-dashboard',
  imports: [DatePipe, DecimalPipe, FormsModule],
  templateUrl: './dashboard.html',
})
export class Dashboard implements OnInit {
  protected readonly api = inject(PortalApi);
  private readonly router = inject(Router);

  protected readonly keys = signal<ApiKey[]>([]);
  protected readonly usage = signal<UsageDay[]>([]);
  protected readonly created = signal<CreatedKey | null>(null);
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  protected readonly copied = signal(false);
  protected readonly confirmDelete = signal(false);
  protected keyName = '';

  protected readonly activeKeys = computed(() => this.keys().filter((k) => !k.revoked_at));
  protected readonly revokedKeys = computed(() => this.keys().filter((k) => k.revoked_at));
  protected readonly canCreate = computed(() => {
    const me = this.api.me();
    return !!me && this.activeKeys().length < me.max_keys;
  });
  protected readonly usedPercent = computed(() => {
    const me = this.api.me();
    if (!me || me.daily_limit === 0) {
      return 100;
    }
    return Math.min(100, Math.round((me.used_today / me.daily_limit) * 100));
  });
  protected readonly usagePeak = computed(() => Math.max(1, ...this.usage().map((d) => d.count)));
  protected readonly usageTotal = computed(() => this.usage().reduce((sum, d) => sum + d.count, 0));

  async ngOnInit(): Promise<void> {
    await this.refresh();
  }

  protected async refresh(): Promise<void> {
    try {
      const [keys, usage] = await Promise.all([this.api.keys(), this.api.usage(), this.api.loadMe()]);
      this.keys.set(keys);
      this.usage.set(usage);
    } catch (err) {
      this.error.set(errorMessage(err));
    }
  }

  protected async createKey(): Promise<void> {
    const name = this.keyName.trim();
    if (!name || this.busy()) {
      return;
    }
    this.busy.set(true);
    this.error.set('');
    try {
      const created = await this.api.createKey(name);
      this.created.set(created);
      this.copied.set(false);
      this.keyName = '';
      this.keys.update((keys) => [created.key, ...keys]);
    } catch (err) {
      this.error.set(errorMessage(err));
    } finally {
      this.busy.set(false);
    }
  }

  protected async copySecret(secret: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(secret);
      this.copied.set(true);
    } catch {
      this.copied.set(false);
    }
  }

  protected async revoke(key: ApiKey): Promise<void> {
    this.error.set('');
    try {
      await this.api.revokeKey(key.id);
      if (this.created()?.key.id === key.id) {
        this.created.set(null);
      }
      this.keys.set(await this.api.keys());
    } catch (err) {
      this.error.set(errorMessage(err));
    }
  }

  protected async deleteAccount(): Promise<void> {
    this.error.set('');
    try {
      await this.api.deleteAccount();
      await this.router.navigateByUrl('/');
    } catch (err) {
      this.error.set(errorMessage(err));
    }
  }

  protected barHeight(count: number): number {
    return count === 0 ? 0 : Math.max(4, Math.round((count / this.usagePeak()) * 100));
  }
}
