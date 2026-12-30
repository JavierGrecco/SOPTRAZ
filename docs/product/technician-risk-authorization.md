# Autorización de riesgos y modo Técnico

**Estado al 30-12-2026:** política aprobada y primer contrato/validador compartido implementados en la rama PR #142. No existe todavía un botón universal ni una integración de este contrato con todos los ejecutores.

## Objetivo

El técnico debe poder decidir y continuar cuando un riesgo es asumible. SOPTRAZ informa y recomienda; el técnico responsable toma la decisión. El producto no debe bloquear por defecto una reparación solo porque falte una garantía opcional.

## Comportamiento de la interfaz

Cuando una acción existente tenga hallazgos anulables, el modo Técnico presenta:

1. Qué se quiere hacer, sobre qué equipo/disco/instalación y con qué parámetros.
2. Qué evidencia está incompleta y qué riesgo concreto se acepta.
3. Qué puede ocurrir: pérdida de datos, fallo de arranque, reinicio, incompatibilidad o ausencia de rollback.
4. Vista previa exacta del plan y sus efectos.
5. Campo para motivo de la decisión.
6. Confirmación escrita que identifica la acción y el objetivo.
7. Botón **Forzar y continuar (modo técnico)**.

Para formateo, borrado de partición, reescritura de tabla, reinstalación o cualquier acción con pérdida irreversible, se añade una segunda confirmación explícita que repite el disco/partición y la consecuencia. La aprobación no debe quedar marcada por un clic vacío en «Aceptar».

## Qué pasa con un bloqueo real

Si SOPTRAZ no tiene un adaptador, no puede abrir el dispositivo, perdió la identidad del medio o detecta bytes distintos de los verificados, el botón no debe fingir que esa acción está disponible. El técnico podrá:

- elegir otra ruta compatible (por ejemplo, imagen raw read-only o una herramienta especialista);
- volver a identificar manualmente el medio y emitir un plan nuevo;
- ejecutar una intervención externa bajo su responsabilidad y registrar evidencia, herramienta, versión y resultado;
- regresar a SOPTRAZ para verificar lo que pueda comprobar.

Esto evita que el técnico quede encerrado en el flujo y, al mismo tiempo, evita que SOPTRAZ invente capacidades o garantías.

## Alcance del permiso

Una autorización solo vale para una intervención, un ID y versión de acción, un objetivo, un plan y un conjunto de hallazgos. Vence como máximo a los cinco minutos. Si cambia cualquiera de esos datos, se invalida. Es de un solo uso y debe registrarse en la auditoría append-only.

## Contrato implementado

El archivo internal/intervention/risk_override.go contiene el modelo RiskOverrideAuthorization y el validador ValidateFor. Rechaza:

- acción, versión de acción, objetivo, intervención o digest distintos;
- cambios en la lista de hallazgos aceptados;
- confirmación escrita que no coincide;
- autorización vencida o con duración mayor a cinco minutos;
- IDs duplicados, razón vacía/corta o marcas de tiempo inválidas.

El esquema público está en internal/contracts/schemas/risk-override-authorization.schema.json.

**Límite actual:** el contrato no autentica por sí mismo al técnico, no se persiste todavía como evento real y no se conecta aún a un ejecutor. Eso se completa por acción, no con un interruptor global de forzado.
