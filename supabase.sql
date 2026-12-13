-- Natália Modas: banco da nuvem (Supabase).
-- Rode UMA vez: Supabase > seu projeto > SQL Editor > New query > cole tudo > Run.
-- Cada conta (e-mail da loja) só enxerga os próprios dados (Row Level Security).

create table if not exists public.registros (
  usuario    uuid        not null default auth.uid() references auth.users (id) on delete cascade,
  tipo       text        not null,          -- produtos, vendas, clientes, notas, foto, xml, cfg, disp...
  id         text        not null,
  dados      jsonb,                         -- o registro inteiro (null quando apagado)
  m          bigint      not null default 0, -- quando o aparelho alterou (a alteração mais nova vence)
  apagado    boolean     not null default false,
  disp       text,                          -- aparelho que alterou por último
  atualizado timestamptz not null default clock_timestamp(),
  primary key (usuario, tipo, id)
);
create index if not exists registros_atualizado on public.registros (usuario, atualizado);

alter table public.registros enable row level security;
drop policy if exists "cada loja ve so o seu" on public.registros;
create policy "cada loja ve so o seu" on public.registros
  for all to authenticated
  using (usuario = (select auth.uid()))
  with check (usuario = (select auth.uid()));

revoke all on public.registros from anon;
grant select, insert, update, delete on public.registros to authenticated;

-- Estoque de uma peça somado por aparelho: cada aparelho guarda em "ed" quanto mexeu (com versão).
-- Junta as entradas de "a" dentro de "b" (fica a versão mais nova de cada aparelho) e refaz o total.
create or replace function public.juntar_estoque(a jsonb, b jsonb) returns jsonb
language sql immutable set search_path = public as $$
  select case
    when b is null or jsonb_typeof(b) <> 'object' then b
    when a is null or jsonb_typeof(a->'ed') is distinct from 'object' then b
    else (
      select jsonb_set(jsonb_set(b, '{ed}', e), '{estoque}',
             to_jsonb(coalesce((b->>'eb')::numeric, 0) + (select coalesce(sum((v->>0)::numeric), 0) from jsonb_each(e) x(k, v))))
      from (
        select coalesce(jsonb_object_agg(k, v), '{}'::jsonb) e from (
          select distinct on (k) k, v from (
            select k, v from jsonb_each(case when jsonb_typeof(b->'ed') = 'object' then b->'ed' else '{}'::jsonb end) x(k, v)
            union all
            select k, v from jsonb_each(a->'ed') y(k, v)
          ) t order by k, (v->>1)::bigint desc
        ) s
      ) z)
  end
$$;

-- Grava vários registros de uma vez. A alteração mais nova vence; numa peça, o estoque de todos os aparelhos é somado
-- (duas vendas ao mesmo tempo, em aparelhos diferentes, nunca se perdem).
create or replace function public.gravar(regs jsonb) returns integer
language sql security invoker set search_path = public as $$
  with x as (
    insert into public.registros as r (usuario, tipo, id, dados, m, apagado, disp, atualizado)
    select auth.uid(), e->>'tipo', e->>'id',
           case when coalesce((e->>'apagado')::boolean, false) then null else e->'dados' end,
           (e->>'m')::bigint, coalesce((e->>'apagado')::boolean, false), e->>'disp', clock_timestamp()
    from jsonb_array_elements(regs) e
    on conflict (usuario, tipo, id) do update set
      dados = case
        when excluded.tipo <> 'produtos' then excluded.dados
        when r.m <= excluded.m then public.juntar_estoque(r.dados, excluded.dados)
        else public.juntar_estoque(excluded.dados, r.dados) end,
      m = greatest(r.m, excluded.m),
      apagado = case when r.m <= excluded.m then excluded.apagado else r.apagado end,
      disp = case when r.m <= excluded.m then excluded.disp else r.disp end,
      atualizado = clock_timestamp()
    where r.m <= excluded.m
       or (excluded.tipo = 'produtos' and not r.apagado and not excluded.apagado
           and public.juntar_estoque(excluded.dados, r.dados) is distinct from r.dados)
    returning 1
  )
  select count(*)::int from x
$$;

-- Apaga tudo da loja na nuvem (usado em "Enviar os dados deste aparelho").
create or replace function public.limpar() returns void
language sql security invoker set search_path = public as $$
  delete from public.registros where usuario = auth.uid()
$$;

revoke all on function public.gravar(jsonb) from public, anon;
revoke all on function public.limpar() from public, anon;
revoke all on function public.juntar_estoque(jsonb, jsonb) from public, anon;
grant execute on function public.gravar(jsonb) to authenticated;
grant execute on function public.limpar() to authenticated;
grant execute on function public.juntar_estoque(jsonb, jsonb) to authenticated;
