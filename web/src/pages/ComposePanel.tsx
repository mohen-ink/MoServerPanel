import { useEffect, useState } from 'react';
import { Layers, Plus, Search, Terminal } from 'lucide-react';
import { ComposeAction, ComposeFiles, ComposeProject, Job } from '../api/client';
import { LogView } from '../components/LogView';
import {
  Alert, Badge, Button, EmptyState, Field, Input, Loading, Modal, ModalFooter, Switch,
  Table, TBody, Td, Textarea, Th, THead, Tr, useConfirm, useToast,
} from '../components/UI';
import { useNode } from '../contexts/NodeContext';
import { useJob } from '../hooks/useJob';

const example = `services:
  web:
    image: httpd:alpine
    restart: unless-stopped
    ports:
      - "127.0.0.1:8080:80"
`;

function ComposeEditor({ project, appsDir, close, saved }: {
  project?: ComposeProject; appsDir: string; close: () => void; saved: (job?: Job) => void;
}) {
  const { api } = useNode();
  const confirm = useConfirm();
  const [name, setName] = useState(project?.name ?? '');
  const [files, setFiles] = useState<ComposeFiles>();
  const [composeYaml, setYaml] = useState(project ? '' : example);
  const [envText, setEnv] = useState('');
  const [startNow, setStartNow] = useState(true);
  const [adopt, setAdopt] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const readOnly = files && !files.managed && !adopt;

  useEffect(() => {
    if (!project) return;
    const controller = new AbortController();
    api.composeFiles(project.name, controller.signal).then(data => {
      if (controller.signal.aborted) return;
      setFiles(data);
      setYaml(data.composeYaml);
      setEnv(data.envText);
    }).catch(err => {
      if (!controller.signal.aborted) setError(err.message);
    });
    return () => controller.abort();
  }, [api, project]);

  const unlock = async () => {
    if (await confirm({
      title: '接管外部项目编辑？', confirmText: '接管编辑',
      description: '保存会写回原目录的配置和 .env，并备份原文件为 .bak。其他面板也可能修改这些文件。本次编辑关闭后将恢复只读。',
    })) setAdopt(true);
  };

  const submit = async () => {
    setBusy(true);
    setError('');
    try {
      if (!project) {
        const result = await api.composeCreate({ name, composeYaml, envText, startNow });
        saved(result.job);
      } else {
        await api.composeSave(name, { composeYaml, envText, adopt });
        const apply = await confirm({
          title: '配置已保存，立即应用？', description: '执行 docker compose up -d，可能会重建配置发生变化的容器。',
          confirmText: '立即应用', cancelText: '稍后应用',
        });
        saved(apply ? (await api.composeAction(name, 'up')).job : undefined);
      }
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal open wide title={project ? `Compose · ${name}` : '新建 Compose'} onClose={() => { if (!busy) close(); }}>
      {project && !files ? error ? <Alert tone="danger">{error}</Alert> : <Loading /> : (
        <form className="space-y-4" onSubmit={e => { e.preventDefault(); if (!readOnly) submit(); }}>
          {files ? (
            <div className="space-y-2">
              <div className="flex items-center gap-3 justify-between">
                <code className="text-xs text-fg-2 break-all">{files.configFile}</code>
                {readOnly && <Button size="sm" className="shrink-0" onClick={unlock}>接管编辑</Button>}
              </div>
              {adopt && <Alert tone="warning">将写回外部项目并备份原配置和 .env。</Alert>}
              {project && project.configFiles.length > 1 && <p className="text-xs text-fg-2">仅编辑第一个配置文件。校验和部署会加载全部 {project.configFiles.length} 个配置文件。</p>}
            </div>
          ) : (
            <Field label="项目名" required hint={`托管目录 ${appsDir}/${name || '<项目名>'}`}>
              <Input required mono maxLength={63} pattern="[a-z0-9][a-z0-9_\-]{0,62}" value={name}
                placeholder="小写字母或数字开头，可使用下划线和短横线" onChange={e => setName(e.target.value)} />
            </Field>
          )}
          <Field label={files?.configFile.split('/').pop() || 'compose.yaml'} required>
            <Textarea mono required rows={11} spellCheck={false} readOnly={readOnly} value={composeYaml} onChange={e => setYaml(e.target.value)} />
          </Field>
          <Field label=".env（可选）">
            <Textarea mono rows={4} spellCheck={false} readOnly={readOnly} placeholder="KEY=VALUE" value={envText} onChange={e => setEnv(e.target.value)} />
          </Field>
          {!project && <Switch label="创建后立即启动" checked={startNow} onChange={setStartNow} />}
          {error && <Alert tone="danger">{error}</Alert>}
          <ModalFooter>
            <Button onClick={close} disabled={busy}>关闭</Button>
            {!readOnly && <Button type="submit" variant="primary" loading={busy}>{project ? '保存配置' : '创建项目'}</Button>}
          </ModalFooter>
        </form>
      )}
    </Modal>
  );
}

const actionLabels = { pull_up: '拉取更新', up: '启动', restart: '重启', down: '下线' };
const jobLabels = { running: '执行中', succeeded: '已完成', failed: '失败', canceled: '已取消' };

function ComposeTask({ task, refresh, dismiss }: { task: Job; refresh: () => void; dismiss: () => void }) {
  const { api } = useNode();
  const [open, setOpen] = useState(true);
  const { job, logs, error, unavailable } = useJob(api, task.id, refresh);
  const current = job ?? task;
  const running = current.state === 'running' && !unavailable;
  const close = () => running ? setOpen(false) : dismiss();
  const label = task.resource?.slice('compose:'.length);
  return (
    <>
      {!open && <Button size="sm" icon={Terminal} onClick={() => setOpen(true)}>{label} · {unavailable ? '任务不可用' : jobLabels[current.state]}</Button>}
      <Modal open={open} wide title={`编排任务 · ${label}`} onClose={close}>
        <div className="space-y-3">
          <div className="flex items-center gap-2 text-sm">
            <Badge tone={current.state === 'succeeded' ? 'success' : current.state === 'failed' ? 'danger' : 'neutral'}>{jobLabels[current.state]}</Badge>
            <code>{current.stage}</code>
          </div>
          <LogView text={logs.map(line => line.text).join('\n')} placeholder={running ? '等待 Compose 输出…' : '无日志输出'} />
          {(error || current.error) && <Alert tone="danger">{error || current.error}</Alert>}
          <ModalFooter><Button onClick={close}>{running ? '后台运行' : '关闭'}</Button></ModalFooter>
        </div>
      </Modal>
    </>
  );
}

export function ComposePanel({ visible, revision, refresh }: { visible: boolean; revision: number; refresh: () => void }) {
  const { api } = useNode();
  const { showToast } = useToast();
  const confirm = useConfirm();
  const [data, setData] = useState<{ items: ComposeProject[]; appsDir: string }>();
  const [query, setQuery] = useState('');
  const [editor, setEditor] = useState<ComposeProject | 'new'>();
  const [tasks, setTasks] = useState<Job[]>([]);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    setError('');
    api.dockerCompose(controller.signal).then(result => {
      if (!controller.signal.aborted) setData(result);
    }).catch(err => {
      if (!controller.signal.aborted) setError(err.message);
    });
    return () => controller.abort();
  }, [api, revision, visible]);

  const track = (job: Job) => setTasks(list => [...list, job]);
  const run = async (p: ComposeProject, action: ComposeAction | 'delete') => {
    if (action === 'delete' && !await confirm({
      title: `删除托管项目 ${p.name}？`, danger: true, confirmText: '下线并删除',
      description: `将先执行 down，再永久删除 ${p.workDir} 及其中的所有文件，包括挂载到该目录的数据。`,
    })) return;
    if (action === 'down' && !await confirm({
      title: `下线项目 ${p.name}？`, danger: true, confirmText: '下线',
      description: '将停止并移除项目容器和网络，保留配置文件。' + (p.managed ? '' : '外部项目下线后可能从列表消失，需从原目录重新启动。'),
    })) return;
    setBusy(true);
    try {
      if (action === 'delete') {
        await api.composeDelete(p.name);
        showToast('success', '托管项目已删除');
        refresh();
      } else {
        track((await api.composeAction(p.name, action)).job);
      }
    } catch (err) {
      showToast('error', (err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const items = data?.items.filter(p => [p.name, p.workDir].some(v => v.toLowerCase().includes(query.trim().toLowerCase())));
  return (
    <div hidden={!visible}>
      <div className="p-4 flex flex-wrap gap-3 items-center">
        <div className="w-full sm:w-64">
          <Input size="sm" icon={Search} type="search" placeholder="搜索项目名或配置目录" value={query} onChange={e => setQuery(e.target.value)} />
        </div>
        {tasks.map(task => <ComposeTask key={task.id} task={task} refresh={refresh} dismiss={() => setTasks(list => list.filter(j => j.id !== task.id))} />)}
        <Button className="ml-auto" variant="primary" icon={Plus} disabled={!data} onClick={() => setEditor('new')}>新建 Compose</Button>
      </div>
      {error && <Alert className="mx-4 mb-4" tone="danger">{error}</Alert>}
      {!items ? !error && <Loading /> : !items.length ? <EmptyState icon={Layers} title={query ? '没有匹配的项目' : '暂无 Compose 项目'} /> : (
        <Table>
          <THead><tr><Th>项目名</Th><Th>状态</Th><Th>配置目录</Th><Th align="right">操作</Th></tr></THead>
          <TBody>
            {items.map(p => (
              <Tr key={p.name}>
                <Td><div className="flex gap-2 items-center"><strong>{p.name}</strong><Badge tone={p.managed ? 'brand' : 'neutral'}>{p.managed ? '托管' : '外部'}</Badge></div></Td>
                <Td><Badge tone={!p.running ? 'neutral' : p.running === p.total ? 'success' : 'warning'}>{p.status || '未知'}</Badge></Td>
                <Td><div className="font-mono text-xs min-w-36 max-w-64 break-all">{p.workDir || '—'}</div></Td>
                <Td>
                  <div className="flex flex-wrap justify-end gap-1 min-w-64">
                    <Button size="sm" variant="ghost" onClick={() => setEditor(p)}>{p.managed ? '编辑' : '查看/编辑'}</Button>
                    {(Object.keys(actionLabels) as ComposeAction[]).map(action => (
                      <Button key={action} size="sm" variant="ghost" disabled={busy} title={action === 'pull_up' ? 'pull + up -d' : action}
                        onClick={() => run(p, action)}>{actionLabels[action]}</Button>
                    ))}
                    {p.managed && <Button size="sm" variant="ghost" className="text-danger-fg" disabled={busy} onClick={() => run(p, 'delete')}>删除</Button>}
                  </div>
                </Td>
              </Tr>
            ))}
          </TBody>
        </Table>
      )}
      {editor && data && <ComposeEditor project={editor === 'new' ? undefined : editor} appsDir={data.appsDir}
        close={() => setEditor(undefined)} saved={job => {
          setEditor(undefined);
          if (job) track(job);
          refresh();
        }} />}
    </div>
  );
}
