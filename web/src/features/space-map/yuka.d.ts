declare module 'yuka' {
  export class Vector3 {
    x: number
    y: number
    z: number
    constructor(x?: number, y?: number, z?: number)
    set(x: number, y: number, z: number): this
    copy(v: Vector3): this
    clone(): Vector3
    length(): number
    squaredLength(): number
    distanceTo(v: Vector3): number
    squaredDistanceTo(v: Vector3): number
  }

  export class Path {
    loop: boolean
    add(waypoint: Vector3): this
    clear(): this
    current(): Vector3
    finished(): boolean
    advance(): this
  }

  export class SteeringBehavior {
    active: boolean
    weight: number
  }

  export class FollowPathBehavior extends SteeringBehavior {
    path: Path
    nextWaypointDistance: number
    constructor(path?: Path, nextWaypointDistance?: number)
  }

  export class ArriveBehavior extends SteeringBehavior {
    target: Vector3
    deceleration: number
    tolerance: number
    constructor(target?: Vector3, deceleration?: number, tolerance?: number)
  }

  export class SeparationBehavior extends SteeringBehavior {
    constructor()
  }

  export class SteeringManager {
    add(behavior: SteeringBehavior): this
    remove(behavior: SteeringBehavior): this
    clear(): this
  }

  export class GameEntity {
    name: string
    active: boolean
    position: Vector3
    boundingRadius: number
    neighborhoodRadius: number
    updateNeighborhood: boolean
    neighbors: GameEntity[]
  }

  export class MovingEntity extends GameEntity {
    velocity: Vector3
    maxSpeed: number
    updateOrientation: boolean
  }

  export class Vehicle extends MovingEntity {
    mass: number
    maxForce: number
    steering: SteeringManager
    smoother: unknown
    constructor()
  }

  export class EntityManager {
    entities: GameEntity[]
    add(entity: GameEntity): this
    remove(entity: GameEntity): this
    clear(): this
    update(delta: number): this
  }
}
