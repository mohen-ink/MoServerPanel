import { useEffect, useState } from 'react';
import { Plus, Trash2 } from 'lucide-react';
import { CreateContainerRequest, DockerContainer, DockerMount, DockerNetwork, DockerPort } from '../api/client';
import { Alert, Button, Field, IconButton, Input, Loading, Modal, ModalFooter, Select, Switch, Textarea } from '../components/UI';
import { useNode } from '../contexts/NodeContext';

export function CreateContainerModal({
  container,
  close,
  saved,
}: {
  container?: DockerContainer;
  close: () => void;
  saved: () => void;
}) {
  const { api } = useNode();
  const editing = !!container;
  const [loading, setLoading] = useState(editing);
  const [composeProject, setComposeProject] = useState('');
  const [name, setName] = useState(container?.name ?? '');
  const [image, setImage] = useState(container?.image ?? '');
  const [network, setNetwork] = useState('');
  const [networks, setNetworks] = useState<DockerNetwork[]>([]);
  const [restart, setRestart] = useState<CreateContainerRequest['restartPolicy']>('no');
  const [ports, setPorts] = useState<DockerPort[]>([]);
  const [volumes, setVolumes] = useState<DockerMount[]>([]);
  const [env, setEnv] = useState('');
  const [cmd, setCmd] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    api.dockerNetworks(controller.signal).then(result => {
      if (!controller.signal.aborted) setNetworks(result.items);
    }).catch(err => {
      if (!controller.signal.aborted) setError(err.message);
    });
    if (container) {
      setLoading(true);
      api.dockerContainerConfig(container.id, controller.signal).then(cfg => {
        if (controller.signal.aborted) return;
        setName(cfg.name);
        setImage(cfg.image);
        setNetwork(cfg.network || '');
        setRestart(cfg.restartPolicy || 'no');
        setPorts(cfg.ports || []);
        setVolumes(cfg.volumes || []);
        setEnv((cfg.env || []).join('\n'));
        setCmd((cfg.cmd || []).join('\n'));
        setComposeProject(cfg.composeProject || '');
      }).catch(err => {
        if (!controller.signal.aborted) setError(err.message);
      }).finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    }
    return () => controller.abort();
  }, [api, container]);

  const submit = async () => {
    setBusy(true);
    setError('');
    const payload: CreateContainerRequest = {
      name: name.trim(),
      image: image.trim(),
      network,
      restartPolicy: restart,
      volumes,
      ports: ports.map(p => ({ ...p, hostIp: p.hostIp.trim() || '127.0.0.1' })),
      env: env.split('\n').filter(line => line.trim()),
      cmd: cmd.trim() ? cmd.split('\n') : undefined,
    };
    try {
      if (container) {
        await api.dockerUpdateContainer(container.id, payload);
      } else {
        await api.dockerCreate(payload);
      }
      saved();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal open wide title={editing ? `编辑容器 · ${container.name}` : '创建容器'} onClose={() => { if (!busy) close(); }}>
      {loading ? <Loading /> : (
        <form className="space-y-4" onSubmit={e => { e.preventDefault(); submit(); }}>
          {editing && (
            <Alert tone={composeProject ? 'warning' : 'info'}>
              {composeProject
                ? `该容器属于 Compose 项目「${composeProject}」。单容器编辑会重建当前容器但不会同步修改 compose.yaml，推荐优先在「Compose 编排」中编辑。若启动失败将自动回滚原容器。`
                : '保存后将使用新配置重建并替换当前容器（保留原有卷数据与标签）；若新容器创建或启动失败，将自动回滚原容器。'}
            </Alert>
          )}
          <div className="grid sm:grid-cols-2 gap-4">
            <Field label="容器名"><Input value={name} onChange={e => setName(e.target.value)} placeholder="留空自动生成" /></Field>
            <Field label="本地镜像" required><Input required mono value={image} onChange={e => setImage(e.target.value)} placeholder="alpine:latest" /></Field>
            <Field label="网络">
              <Select value={network} onChange={e => setNetwork(e.target.value)}>
                <option value="">引擎默认网络</option>
                {networks.map(n => <option key={n.id} value={n.name}>{n.name} ({n.driver})</option>)}
                {network && !networks.some(n => n.name === network) && (
                  <option value={network}>{network}</option>
                )}
              </Select>
            </Field>
            <Field label="重启策略">
              <Select value={restart} onChange={e => setRestart(e.target.value as typeof restart)}>
                <option value="no">不自动重启</option><option value="always">始终重启</option>
                <option value="unless-stopped">除非手动停止</option><option value="on-failure">失败时重启</option>
              </Select>
            </Field>
          </div>
          <div className="space-y-2">
            <div className="flex items-center justify-between text-sm">端口映射
              <Button size="sm" icon={Plus} onClick={() => setPorts([...ports, { hostIp: '127.0.0.1', hostPort: 0, containerPort: 0, protocol: 'tcp' }])}>添加端口</Button>
            </div>
            {ports.map((port, index) => {
              const update = (patch: Partial<DockerPort>) => setPorts(ports.map((p, i) => i === index ? { ...p, ...patch } : p));
              return (
                <div key={index} className="grid grid-cols-2 sm:grid-cols-[1.5fr_1fr_1fr_6rem_auto] items-center gap-2">
                  <Input mono aria-label="宿主机 IP" placeholder="宿主机 IP" value={port.hostIp} onChange={e => update({ hostIp: e.target.value })} />
                  <Input required type="number" min={1} max={65535} placeholder="宿主端口" aria-label="宿主端口"
                    value={port.hostPort || ''} onChange={e => update({ hostPort: Number(e.target.value) })} />
                  <Input required type="number" min={1} max={65535} placeholder="容器端口" aria-label="容器端口"
                    value={port.containerPort || ''} onChange={e => update({ containerPort: Number(e.target.value) })} />
                  <Select aria-label="协议" value={port.protocol} onChange={e => update({ protocol: e.target.value })}>
                    <option value="tcp">TCP</option><option value="udp">UDP</option><option value="sctp">SCTP</option>
                  </Select>
                  <IconButton title="移除端口" icon={Trash2} onClick={() => setPorts(ports.filter((_, i) => i !== index))} />
                </div>
              );
            })}
            {ports.some(p => ['', '0.0.0.0', '::'].includes(p.hostIp.trim())) &&
              <Alert tone="warning">绑定 0.0.0.0 或 :: 可能将端口暴露到公网。留空默认绑定 127.0.0.1。</Alert>}
          </div>
          <div className="space-y-2">
            <div className="flex items-center justify-between text-sm">目录 / 卷挂载
              <Button size="sm" icon={Plus} onClick={() => setVolumes([...volumes, { hostPath: '', containerPath: '', readOnly: false }])}>添加挂载</Button>
            </div>
            {volumes.map((v, index) => {
              const update = (patch: Partial<DockerMount>) => setVolumes(volumes.map((item, i) => i === index ? { ...item, ...patch } : item));
              return (
                <div key={index} className="grid grid-cols-2 sm:grid-cols-[1fr_1fr_auto_auto] gap-2 items-center">
                  <Input required mono aria-label="宿主机路径或卷名" placeholder="宿主机 /srv/data 或卷名" value={v.hostPath} onChange={e => update({ hostPath: e.target.value })} />
                  <Input required mono aria-label="容器路径" placeholder="容器 /data" value={v.containerPath} onChange={e => update({ containerPath: e.target.value })} />
                  <Switch label="只读" checked={v.readOnly} onChange={readOnly => update({ readOnly })} />
                  <IconButton icon={Trash2} title="移除挂载" onClick={() => setVolumes(volumes.filter((_, i) => i !== index))} />
                </div>
              );
            })}
          </div>
          <Field label="环境变量"><Textarea mono rows={4} placeholder="每行一个 KEY=VALUE" value={env} onChange={e => setEnv(e.target.value)} /></Field>
          <Field label="启动命令"><Textarea mono rows={2} placeholder="留空使用镜像默认命令。首行命令，其后每行一个参数" value={cmd} onChange={e => setCmd(e.target.value)} /></Field>
          {error && <Alert tone="danger">{error}</Alert>}
          <ModalFooter>
            <Button disabled={busy} onClick={close}>取消</Button>
            <Button type="submit" variant="primary" loading={busy}>{editing ? '保存并重建容器' : '创建并启动'}</Button>
          </ModalFooter>
        </form>
      )}
    </Modal>
  );
}
